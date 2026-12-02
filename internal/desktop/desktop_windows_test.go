package desktop

import (
	"encoding/base64"
	"encoding/binary"
	"reflect"
	"testing"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

func TestScheduledArgumentsStayInReminderModeAndPreservePaths(t *testing.T) {
	home := `C:\Users\Some User\ResetWatch & samples`
	codex := `C:\Example Path\codex.cmd`
	got, err := windows.DecomposeCommandLine("resetwatch.exe " + taskArguments(home, codex))
	want := []string{"resetwatch.exe", "run", "--notify", "--background", "--home", home, "--codex-bin", codex}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, err=%v, want %q", got, err, want)
	}
}

func TestPowerShellEncodingPreservesUnicode(t *testing.T) {
	script := "Write-Output 'ResetWatch 🍵'"
	bytes, err := base64.StdEncoding.DecodeString(encodeScript(script))
	if err != nil {
		t.Fatal(err)
	}
	units := make([]uint16, len(bytes)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(bytes[i*2:])
	}
	if got := string(utf16.Decode(units)); got != script {
		t.Fatalf("got %q, want %q", got, script)
	}
}
