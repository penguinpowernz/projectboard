//go:build windows

package main

import "os"

// ownedByUs: Windows has no uid; the temp dir is per-user already.
func ownedByUs(os.FileInfo) bool { return true }
