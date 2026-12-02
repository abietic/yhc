//go:build unix

package plugins

import "syscall"

const metadataReadFlags = syscall.O_RDONLY | syscall.O_NONBLOCK
