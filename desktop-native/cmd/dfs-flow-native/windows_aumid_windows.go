//go:build windows

package main

import (
	"flag"
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

const (
	appUserModelID = "com.rom4n2.dfsflow.native"
	appDisplayName = "dfs-flow 工作台"
)

var (
	shell32DLL                                  = syscall.NewLazyDLL("shell32.dll")
	procSetCurrentProcessExplicitAppUserModelID = shell32DLL.NewProc("SetCurrentProcessExplicitAppUserModelID")
)

func shouldSkipWindowsAUMID(selfTest bool) bool {
	return selfTest || os.Getenv("DFS_FLOW_DISABLE_AUMID") == "1" || flag.Lookup("test.v") != nil
}

// initWindowsAUMID 在注册表 HKCU 中写入 AppUserModelId 并绑定当前进程，避免 Windows 静默丢弃 Toast 通知。
func initWindowsAUMID(selfTest bool) bool {
	if shouldSkipWindowsAUMID(selfTest) {
		return false
	}
	keyPath := `Software\Classes\AppUserModelId\` + appUserModelID
	key, _, err := registry.CreateKey(registry.CURRENT_USER, keyPath, registry.SET_VALUE)
	if err == nil {
		_ = key.SetStringValue("DisplayName", appDisplayName)
		_ = key.Close()
	}
	ptr, err := syscall.UTF16PtrFromString(appUserModelID)
	if err != nil {
		return false
	}
	_, _, _ = procSetCurrentProcessExplicitAppUserModelID.Call(uintptr(unsafe.Pointer(ptr)))
	return true
}
