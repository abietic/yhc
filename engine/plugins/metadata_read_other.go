//go:build !unix

package plugins

import "os"

const metadataReadFlags = os.O_RDONLY
