package browser

import (
	"context"

	"golang.org/x/sys/windows"
)

func open(_ context.Context, target string) error {
	operation, _ := windows.UTF16PtrFromString("open")
	page, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, operation, page, nil, nil, windows.SW_SHOWNORMAL)
}
