//go:build windows

package main

// 把模组 DLL 注入已启动的游戏进程。
//
// 采用最朴素的远线程方式：VirtualAllocEx 写路径 → CreateRemoteThread 调
// LoadLibraryW。模组自身在 DllMain 里起线程等待 GameAssembly.dll，因此这里
// 不需要精确卡注入时机。失败由调用方写日志，不阻断游戏启动。

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modKernel32             = windows.NewLazySystemDLL("kernel32.dll")
	procVirtualAllocEx      = modKernel32.NewProc("VirtualAllocEx")
	procVirtualFreeEx       = modKernel32.NewProc("VirtualFreeEx")
	procWriteProcessMemory  = modKernel32.NewProc("WriteProcessMemory")
	procCreateRemoteThread  = modKernel32.NewProc("CreateRemoteThread")
	procWaitForSingleObject = modKernel32.NewProc("WaitForSingleObject")
	procCloseHandle         = modKernel32.NewProc("CloseHandle")
	procGetProcAddress      = modKernel32.NewProc("GetProcAddress")
)

var loadLibraryWName = []byte("LoadLibraryW\x00")

func injectDLL(pid int, dllPath string) error {
	if pid <= 0 {
		return fmt.Errorf("无效进程号: %d", pid)
	}
	abs, err := filepath.Abs(dllPath)
	if err != nil {
		return err
	}
	if _, err := os.Stat(abs); err != nil {
		return fmt.Errorf("注入文件不存在: %w", err)
	}
	pathUTF16, err := syscall.UTF16FromString(abs)
	if err != nil {
		return err
	}
	size := uintptr(len(pathUTF16) * 2)

	hProcess, err := windows.OpenProcess(
		windows.PROCESS_CREATE_THREAD|windows.PROCESS_QUERY_INFORMATION|
			windows.PROCESS_VM_OPERATION|windows.PROCESS_VM_WRITE|windows.PROCESS_VM_READ,
		false, uint32(pid))
	if err != nil {
		return fmt.Errorf("打开游戏进程失败: %w", err)
	}
	defer windows.CloseHandle(hProcess)

	remote, _, callErr := procVirtualAllocEx.Call(
		uintptr(hProcess), 0, size,
		uintptr(windows.MEM_COMMIT|windows.MEM_RESERVE),
		uintptr(windows.PAGE_READWRITE))
	if remote == 0 {
		return fmt.Errorf("分配远程内存失败: %v", callErr)
	}
	defer procVirtualFreeEx.Call(uintptr(hProcess), remote, 0, uintptr(windows.MEM_RELEASE))

	var written uintptr
	ok, _, callErr := procWriteProcessMemory.Call(
		uintptr(hProcess), remote,
		uintptr(unsafe.Pointer(&pathUTF16[0])), size,
		uintptr(unsafe.Pointer(&written)))
	if ok == 0 {
		return fmt.Errorf("写入远程内存失败: %v", callErr)
	}

	loadLibrary, _, callErr := procGetProcAddress.Call(
		modKernel32.Handle(), uintptr(unsafe.Pointer(&loadLibraryWName[0])))
	if loadLibrary == 0 {
		return fmt.Errorf("定位 LoadLibraryW 失败: %v", callErr)
	}

	thread, _, callErr := procCreateRemoteThread.Call(
		uintptr(hProcess), 0, 0, loadLibrary, remote, 0, 0)
	if thread == 0 {
		return fmt.Errorf("创建远程线程失败: %v", callErr)
	}
	defer procCloseHandle.Call(thread)
	procWaitForSingleObject.Call(thread, 5000)
	return nil
}
