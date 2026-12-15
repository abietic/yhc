//go:build !darwin

package cmd

import "github.com/spf13/cobra"

func addNativeUseCommand(*cobra.Command) {}
