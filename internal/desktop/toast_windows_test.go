package desktop

import (
	"encoding/xml"
	"os"
	"strings"
	"testing"

	"resetwatch/internal/notice"
)

func TestToastUsesStructuredTextAndProtocolAction(t *testing.T) {
	message := notice.Message{
		Title: "Reset expires soon", Body: `Full reset <Weekly & 5 hr>`,
		Detail: "Expires at 22:24", ActionLabel: `Open "Usage"`, ActionURL: "https://claude.ai/settings/usage",
	}
	var document struct {
		Root       xml.Name
		Activation string   `xml:"activationType,attr"`
		Launch     string   `xml:"launch,attr"`
		Text       []string `xml:"visual>binding>text"`
		Action     struct {
			Label string `xml:"content,attr"`
			URL   string `xml:"arguments,attr"`
		} `xml:"actions>action"`
	}
	if err := xml.Unmarshal([]byte(toastXML(message, "file:///C:/Test%20Folder/clock.png")), &document); err != nil {
		t.Fatal(err)
	}
	if document.Activation != "protocol" || document.Launch != message.ActionURL ||
		document.Action.Label != message.ActionLabel || document.Action.URL != message.ActionURL ||
		len(document.Text) != 3 || document.Text[1] != message.Body {
		t.Fatalf("unexpected toast payload: %+v", document)
	}
	if testPayload := toastXML(notice.Message{Title: "Test"}, ""); strings.Contains(testPayload, "<actions>") {
		t.Fatal("test notification was given an action")
	}
}

func TestNotificationIconIsStoredAndReused(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	path, err := saveNotificationIcon()
	if err != nil {
		t.Fatal(err)
	}
	stat, err := os.Stat(path)
	if err != nil || stat.Size() != int64(len(notificationIcon)) {
		t.Fatalf("icon file %+v, error %v", stat, err)
	}
	second, err := saveNotificationIcon()
	if err != nil || second != path {
		t.Fatalf("icon path %q, error %v", second, err)
	}
}
