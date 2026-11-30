//go:build (!darwin && !windows) || (darwin && !cgo) || server

package apphost

import "unsafe"

func syncNativeWindowAppearance(window unsafe.Pointer, tone string, glassEnabled bool) {}
