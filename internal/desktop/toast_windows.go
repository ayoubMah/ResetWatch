package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/xml"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"resetwatch/internal/notice"
)

//go:embed notify.ps1
var notificationScript string

//go:embed notification-icon.png
var notificationIcon []byte

func Notify(ctx context.Context, message notice.Message) error {
	path, err := saveNotificationIcon()
	if err != nil {
		return fmt.Errorf("prepare Windows notification icon: %w", err)
	}
	iconURL := url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(path)}
	payload := toastXML(message, iconURL.String())
	digest := sha256.Sum256([]byte(payload))
	expiry := ""
	if !message.Expires.IsZero() {
		expiry = message.Expires.Format(time.RFC3339)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	_, err = powershell(ctx, notificationScript,
		"RESETWATCH_TOAST_XML="+payload,
		"RESETWATCH_TOAST_ICON="+path,
		"RESETWATCH_TOAST_EXPIRES="+expiry,
		fmt.Sprintf("RESETWATCH_TOAST_TAG=%x", digest[:6]),
	)
	if err != nil {
		return fmt.Errorf("Windows notification: %w", err)
	}
	return nil
}

func saveNotificationIcon() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cache, "resetwatch", "notifications")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "clock.png")
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, notificationIcon) {
		return path, nil
	}
	return path, os.WriteFile(path, notificationIcon, 0600)
}

func toastXML(message notice.Message, iconURL string) string {
	var xml strings.Builder
	xml.WriteString("<toast")
	hasAction := message.ActionURL != "" && message.ActionLabel != ""
	if hasAction {
		xml.WriteString(` activationType="protocol" launch="` + escapeXML(message.ActionURL) + `"`)
	}
	xml.WriteString(`><visual><binding template="ToastGeneric"><image placement="appLogoOverride" src="`)
	xml.WriteString(escapeXML(iconURL))
	xml.WriteString(`"/>`)
	for _, line := range []string{message.Title, message.Body, message.Detail} {
		if line != "" {
			xml.WriteString("<text>" + escapeXML(line) + "</text>")
		}
	}
	xml.WriteString("</binding></visual>")
	if hasAction {
		xml.WriteString(`<actions><action activationType="protocol" content="`)
		xml.WriteString(escapeXML(message.ActionLabel) + `" arguments="` + escapeXML(message.ActionURL) + `"/></actions>`)
	}
	xml.WriteString("</toast>")
	return xml.String()
}

func escapeXML(value string) string {
	var escaped strings.Builder
	xml.EscapeText(&escaped, []byte(value))
	return escaped.String()
}
