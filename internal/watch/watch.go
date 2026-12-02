// Package watch polls providers and handles deadlines without a terminal UI.
package watch

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"time"

	"resetwatch/internal/local"
	"resetwatch/internal/notice"
	"resetwatch/internal/report"
	"resetwatch/internal/reset"
)

const (
	leadTime    = 30 * time.Minute
	autoLead    = time.Minute
	pollEvery   = 30 * time.Second
	retryPoll   = 5 * time.Second
	historySize = 100
)

type Options struct {
	DryRun            bool
	AutoCodex         bool
	UseSavedAutoCodex bool
	Notify            func(ctx context.Context, message notice.Message) error
}

func (o Options) AutomaticCodex(cfg local.Config) bool {
	return !o.DryRun && o.plansCodex(cfg)
}

func (o Options) plansCodex(cfg local.Config) bool {
	return cfg.Codex && (o.AutoCodex || (o.UseSavedAutoCodex && cfg.AutoRedeemCodex))
}

type watcher struct {
	store   local.Store
	state   local.State
	open    reset.Open
	out     io.Writer
	options Options
	now     func() time.Time
	issue   string
	pollErr string
}

func Run(ctx context.Context, store local.Store, open reset.Open, out io.Writer, options Options) error {
	if !options.DryRun {
		unlock, err := store.Lock("watcher")
		if err != nil {
			return err
		}
		defer unlock()
	}
	if options.Notify != nil && !options.DryRun {
		unlockReminders, err := store.LockReminders(ctx)
		if err != nil {
			return err
		}
		defer unlockReminders()
	}
	state, err := store.State()
	if err != nil {
		return err
	}
	w := watcher{store: store, state: state, open: open, out: out, options: options, now: time.Now}
	for ctx.Err() == nil {
		timer := time.NewTimer(w.poll(ctx))
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
	return nil
}

func (w *watcher) poll(ctx context.Context) time.Duration {
	cfg, err := w.store.Config()
	if err == nil {
		err = w.tick(ctx, cfg)
	}
	if err == nil {
		w.pollErr = ""
		return w.nextDelay(cfg)
	}
	if ctx.Err() == nil && w.pollErr != err.Error() {
		w.pollErr = err.Error()
		if logErr := w.event("ResetWatch", "Watcher will retry. "+w.pollErr); logErr != nil {
			fmt.Fprintln(w.out, "ResetWatch will retry:", err)
		}
	}
	return retryPoll
}

func (w *watcher) tick(ctx context.Context, cfg local.Config) error {
	if err := w.claude(ctx, cfg); err != nil {
		return err
	}
	if !cfg.Codex {
		return nil
	}
	if err := w.expirations(); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	if !w.options.DryRun {
		unlock, err := w.store.LockCodexAction(ctx)
		if err != nil {
			return err
		}
		defer unlock()
		// Sign-out can disable tracking while this poll is waiting to start.
		cfg, err = w.store.Config()
		if err != nil || !cfg.Codex {
			return err
		}
	}
	session, err := w.open(ctx)
	if err != nil {
		if ctx.Err() == context.Canceled {
			return nil
		}
		return w.codexUnavailable(ctx, err.Error())
	}
	defer session.Close()
	snapshot, err := session.Read(ctx)
	if err != nil {
		if ctx.Err() == context.Canceled {
			return nil
		}
		return w.codexUnavailable(ctx, err.Error())
	}
	if snapshot.Available == nil {
		return w.codexUnavailable(ctx, "Codex did not report earned-reset information")
	}
	w.issue = ""

	checkedAt := w.now().UTC()
	w.state.CodexCheckedAt = checkedAt
	for _, grant := range snapshot.Grants {
		entry := w.state.Codex[grant.ID]
		if !entry.Grant.Expires.Equal(grant.Expires) {
			entry.Reminded, entry.Notified, entry.DeadlineSeen = false, false, false
			if entry.Status == "simulated" {
				entry.Status = ""
			}
		}
		entry.Grant, entry.SeenAt = grant, checkedAt
		w.state.Codex[grant.ID] = entry
	}
	if err := w.save(); err != nil {
		return err
	}
	if err := w.verify(snapshot, ""); err != nil {
		return err
	}

	report.Sort(snapshot.Grants)
	for _, grant := range snapshot.Grants {
		entry := w.state.Codex[grant.ID]
		now := w.now()
		if !inWindow(grant.Expires, now, leadTime) || entry.Finished() {
			continue
		}
		planned := w.options.plansCodex(cfg) && grant.Kind == reset.CodexRateLimits
		if !planned || w.options.DryRun || !inWindow(grant.Expires, now, autoLead) {
			if err := w.remind(ctx, entry, false, planned); err != nil {
				return err
			}
			continue
		}
		if now.Before(entry.RetryAt) {
			continue
		}
		// Read fresh provider data before another grant can be attempted.
		if entry.AccountID != "" && entry.AccountID != snapshot.AccountID {
			return w.codexIssue("Codex account changed since the prior attempt. Redemption skipped.")
		}
		if err := w.attempt(ctx, session, entry, snapshot.AccountID); err != nil {
			return err
		}
		entry = w.state.Codex[grant.ID]
		// If we only discovered this grant during its final minute, offer a
		// reminder after attempting redemption so the toast cannot delay it.
		if !entry.Finished() && w.canNotify(ctx) && !entry.Notified && inWindow(grant.Expires, w.now(), autoLead) {
			return w.remind(ctx, entry, false, true)
		}
		return nil
	}

	// A lost response can leave the grant absent because the backend already
	// consumed it. Reconcile only an in-window attempt on the same account,
	// always sending its original grant ID and key.
	if w.options.AutomaticCodex(cfg) && snapshot.AccountID != "" && snapshot.Complete() {
		for _, entry := range w.state.Codex {
			now := w.now()
			if entry.Status == local.Retrying && entry.Key != "" && entry.Grant.Kind == reset.CodexRateLimits &&
				entry.AccountID == snapshot.AccountID &&
				!snapshot.Has(entry.Grant.ID) && inWindow(entry.Grant.Expires, now, autoLead) && !now.Before(entry.RetryAt) {
				return w.attempt(ctx, session, entry, snapshot.AccountID)
			}
		}
	}
	return nil
}

func (w *watcher) remind(ctx context.Context, entry local.Entry, cached, planned bool) error {
	text := fmt.Sprintf("%s expires %s", report.Title(entry.Grant), report.Time(entry.Grant.Expires))
	if cached {
		text = "Last seen grant. " + text
	}
	note := text
	simulation := !cached && planned && w.options.DryRun && inWindow(entry.Grant.Expires, w.now(), autoLead)
	switch {
	case cached:
		note += ". Live availability could not be checked."
	case entry.Grant.Kind != reset.CodexRateLimits:
		note += ". Coverage type is unsupported for automatic redemption."
	case simulation:
		note += ". Would ask Codex to redeem this grant. Codex decides window eligibility."
	case planned:
		note += ". Automatic redemption runs in the final minute."
	default:
		note += ". Automatic redemption is off."
	}
	if !entry.Reminded || (simulation && entry.Status != "simulated") {
		entry.Reminded = true
		if simulation {
			entry.Status = "simulated"
		}
		w.state.Codex[entry.Grant.ID] = entry
		if err := w.event("Codex", note); err != nil {
			return err
		}
	}
	if w.canNotify(ctx) && !entry.Notified && inWindow(entry.Grant.Expires, w.now(), leadTime) {
		entry.Notified = true
		w.state.Codex[entry.Grant.ID] = entry
		if err := w.save(); err != nil {
			entry.Notified = false
			w.state.Codex[entry.Grant.ID] = entry
			return err
		}
		body := report.Title(entry.Grant)
		if cached {
			body = "Last seen grant · " + body
		}
		return w.notify(ctx, notice.Message{
			Title: "Codex reset expiring", Body: body,
			Detail: "Expires " + report.Time(entry.Grant.Expires), Expires: entry.Grant.Expires,
		})
	}
	return nil
}

func (w *watcher) codexUnavailable(ctx context.Context, text string) error {
	if err := w.codexIssue(text); err != nil {
		return err
	}
	if !w.canNotify(ctx) {
		return nil
	}
	for _, entry := range w.state.Codex {
		if !entry.Finished() && w.state.SeenInLastCodexCheck(entry) && inWindow(entry.Grant.Expires, w.now(), leadTime) {
			if err := w.remind(ctx, entry, true, false); err != nil {
				return err
			}
		}
	}
	return nil
}

func (w *watcher) attempt(ctx context.Context, session reset.Session, entry local.Entry, accountID string) error {
	now := w.now()
	if ctx.Err() != nil || !inWindow(entry.Grant.Expires, now, autoLead) {
		return nil
	}
	cfg, err := w.store.Config()
	if err != nil {
		return err
	}
	if !w.options.AutomaticCodex(cfg) {
		return nil
	}
	prior := entry
	if entry.Key == "" {
		entry.Key = newKey()
		entry.AccountID = accountID
	}
	entry.Tries++
	entry.RetryAt = now.Add(retryDelay(entry.Tries))
	previous := entry.Status
	entry.Status = local.Retrying
	// Persist the key before sending a request that could outlive this process.
	w.state.Codex[entry.Grant.ID] = entry
	if err := w.save(); err != nil {
		w.state.Codex[entry.Grant.ID] = prior
		return err
	}
	cfg, err = w.store.Config()
	if err != nil || ctx.Err() != nil || !w.options.AutomaticCodex(cfg) || !inWindow(entry.Grant.Expires, w.now(), autoLead) {
		w.state.Codex[entry.Grant.ID] = prior
		if restoreErr := w.save(); restoreErr != nil && err == nil {
			err = restoreErr
		}
		return err
	}
	consumeCtx, cancel := context.WithDeadline(ctx, entry.Grant.Expires)
	outcome, redeemErr := session.Redeem(consumeCtx, entry.Grant.ID, entry.Key)
	cancel()
	title := report.Title(entry.Grant)
	if redeemErr != nil {
		return w.event("Codex", fmt.Sprintf("%s redemption could not be confirmed, attempt %d. %s", title, entry.Tries, redeemErr))
	}
	switch outcome {
	case reset.Reset, reset.AlreadyRedeemed:
		entry.Status = local.Pending
		w.state.Codex[entry.Grant.ID] = entry
		if err := w.event("Codex", title+" redemption reported by Codex. Checking refreshed limits."); err != nil {
			return err
		}
		fresh, err := session.Read(ctx)
		if err != nil {
			return w.codexIssue("Redemption verification pending. " + err.Error())
		}
		return w.verify(fresh, entry.Grant.ID)
	case reset.NothingToReset:
		entry.Status = local.Waiting
		w.state.Codex[entry.Grant.ID] = entry
		if previous != local.Waiting {
			return w.event("Codex", title+": no eligible usage window. Will retry until expiry.")
		}
		return w.save()
	case reset.NoCredit:
		entry.Status = local.NoCredit
		w.state.Codex[entry.Grant.ID] = entry
		return w.event("Codex", title+": Codex reported no available earned reset.")
	default:
		return w.event("Codex", title+": unexpected redemption outcome. Verification is unavailable.")
	}
}

func (w *watcher) verify(snapshot reset.Snapshot, sameSessionGrant string) error {
	if !snapshot.Complete() {
		return nil
	}
	for _, entry := range w.state.Codex {
		if entry.Status != local.Pending || entry.AccountID != snapshot.AccountID {
			continue
		}
		if entry.AccountID == "" && entry.Grant.ID != sameSessionGrant {
			continue
		}
		if snapshot.Has(entry.Grant.ID) {
			continue
		}
		entry.Status = local.Verified
		w.state.Codex[entry.Grant.ID] = entry
		if err := w.record(local.Action{
			At: w.now().UTC(), Provider: "Codex", Kind: local.CodexRedemptionVerified, GrantExpiry: entry.Grant.Expires,
			Text: report.Title(entry.Grant) + " verified in refreshed limits. The grant is no longer available.",
		}); err != nil {
			return err
		}
	}
	return nil
}

func (w *watcher) expirations() error {
	now := w.now()
	for _, entry := range w.state.Codex {
		if entry.DeadlineSeen || entry.Finished() || entry.Grant.Expires.IsZero() || now.Before(entry.Grant.Expires) {
			continue
		}
		entry.DeadlineSeen = true
		w.state.Codex[entry.Grant.ID] = entry
		text := report.Title(entry.Grant) + ": deadline passed without a confirmed ResetWatch redemption."
		if entry.Status == local.Waiting {
			text += " Codex last reported no eligible usage window."
		}
		if err := w.event("Codex", text); err != nil {
			return err
		}
	}
	return nil
}

func (w *watcher) claude(ctx context.Context, cfg local.Config) error {
	if !cfg.Claude || cfg.ClaudeExpiry.IsZero() {
		return nil
	}
	if !w.state.ClaudeExpiry.Equal(cfg.ClaudeExpiry) {
		w.state.ClaudeExpiry = cfg.ClaudeExpiry
		w.state.ClaudeStage = ""
		w.state.ClaudeNotified = false
	}
	if !w.now().Before(cfg.ClaudeExpiry) && w.state.ClaudeStage != "expired" {
		w.state.ClaudeStage = "expired"
		return w.event("Claude", "Manual reset deadline passed at "+report.Time(cfg.ClaudeExpiry)+" | "+report.ClaudeUsage)
	}
	if !inWindow(cfg.ClaudeExpiry, w.now(), leadTime) {
		return nil
	}
	message := "Manual reset expires " + report.Time(cfg.ClaudeExpiry) + " | " + report.ClaudeUsage
	if w.state.ClaudeStage == "" {
		w.state.ClaudeStage = "reminded"
		if err := w.event("Claude", message); err != nil {
			return err
		}
	}
	if w.canNotify(ctx) && !w.state.ClaudeNotified {
		w.state.ClaudeNotified = true
		if err := w.save(); err != nil {
			w.state.ClaudeNotified = false
			return err
		}
		return w.notify(ctx, notice.Message{
			Title: "Claude reset expiring", Body: "Manual usage reset",
			Detail: "Expires " + report.Time(cfg.ClaudeExpiry), Expires: cfg.ClaudeExpiry,
			ActionLabel: "Open Claude Usage", ActionURL: report.ClaudeUsage,
		})
	}
	return nil
}

func (w *watcher) canNotify(ctx context.Context) bool {
	return w.options.Notify != nil && !w.options.DryRun && ctx.Err() == nil
}

func (w *watcher) notify(ctx context.Context, message notice.Message) error {
	err := w.options.Notify(ctx, message)
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		return w.event("ResetWatch", message.Title+". Desktop notification failed. "+err.Error())
	}
	return w.event("ResetWatch", message.Title+". Desktop notification sent.")
}

func (w *watcher) nextDelay(cfg local.Config) time.Duration {
	now := w.now()
	delay := pollEvery
	consider := func(deadline time.Time) {
		if remaining := deadline.Sub(now); remaining > 0 && remaining < delay {
			delay = remaining
		}
	}
	if cfg.Claude && !cfg.ClaudeExpiry.IsZero() {
		consider(cfg.ClaudeExpiry.Add(-leadTime))
		consider(cfg.ClaudeExpiry)
	}
	if cfg.Codex {
		for _, entry := range w.state.Codex {
			if !entry.Finished() && !entry.Grant.Expires.IsZero() {
				consider(entry.Grant.Expires.Add(-leadTime))
				consider(entry.Grant.Expires)
				if w.options.plansCodex(cfg) && entry.Grant.Kind == reset.CodexRateLimits {
					consider(entry.Grant.Expires.Add(-autoLead))
					if !w.options.DryRun && inWindow(entry.Grant.Expires, now, autoLead) {
						consider(entry.RetryAt)
						if w.issue == "" && w.state.SeenInLastCodexCheck(entry) && !now.Before(entry.RetryAt) {
							// Refresh promptly for another grant due now, without
							// using a snapshot from before the previous attempt.
							consider(now.Add(time.Second))
						}
					}
				}
			}
		}
	}
	return delay
}

func (w *watcher) codexIssue(text string) error {
	if text == w.issue {
		return nil
	}
	w.issue = text
	return w.event("Codex", text)
}

func (w *watcher) event(provider, text string) error {
	return w.record(local.Action{At: w.now().UTC(), Provider: provider, Text: text})
}

func (w *watcher) record(action local.Action) error {
	w.state.History = append(w.state.History, action)
	if len(w.state.History) > historySize {
		w.state.History = w.state.History[len(w.state.History)-historySize:]
	}
	if err := w.save(); err != nil {
		return err
	}
	prefix := ""
	if w.options.DryRun {
		prefix = "[dry run] "
	}
	fmt.Fprintf(w.out, "%s %s%s | %s\n", report.Time(action.At), prefix, action.Provider, action.Text)
	return nil
}

func (w *watcher) save() error {
	if w.options.DryRun {
		return nil
	}
	return w.store.Save(w.state)
}

func inWindow(expiry, now time.Time, lead time.Duration) bool {
	return !expiry.IsZero() && now.Before(expiry) && !now.Before(expiry.Add(-lead))
}

func retryDelay(tries int) time.Duration {
	return 15 * time.Second * time.Duration(1<<min(tries-1, 2))
}

func newKey() string {
	var bytes [16]byte
	rand.Read(bytes[:])
	bytes[6] = (bytes[6] & 0x0f) | 0x40
	bytes[8] = (bytes[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", bytes[:4], bytes[4:6], bytes[6:8], bytes[8:10], bytes[10:])
}
