package engine

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	if os.Getenv("NODE_ENV") == "" {
		_ = os.Setenv("NODE_ENV", "test")
	}
	os.Exit(m.Run())
}
