package keybindings

import "runtime"

// Block represents a set of keybindings for a specific context.
type Block struct {
	Context  Context
	Bindings map[string]Action // key pattern -> action
}

// DefaultBindings returns the default keybinding blocks.
// Mirrors src/keybindings/defaultBindings.ts.
func DefaultBindings() []Block {
	modeCycleKey := "shift+tab"
	if runtime.GOOS == "windows" {
		modeCycleKey = "meta+m"
	}

	return []Block{
		{
			Context: ContextGlobal,
			Bindings: map[string]Action{
				"ctrl+c":       ActionAppInterrupt,
				"ctrl+d":       ActionAppExit,
				"ctrl+l":       ActionAppRedraw,
				"ctrl+t":       ActionAppToggleTodos,
				"ctrl+o":       ActionAppToggleTranscript,
				"ctrl+r":       ActionHistorySearch,
				"ctrl+shift+f": ActionAppGlobalSearch,
				"ctrl+shift+p": ActionAppQuickOpen,
			},
		},
		{
			Context: ContextChat,
			Bindings: map[string]Action{
				"escape":        ActionChatCancel,
				"ctrl+x ctrl+k": ActionChatKillAgents,
				modeCycleKey:    ActionChatCycleMode,
				"meta+p":        ActionChatModelPicker,
				"meta+o":        ActionChatFastMode,
				"meta+t":        ActionChatThinkingToggle,
				"enter":         ActionChatSubmit,
				"up":            ActionHistoryPrevious,
				"down":          ActionHistoryNext,
				"ctrl+_":        ActionChatUndo,
				"ctrl+shift+-":  ActionChatUndo,
				"ctrl+x ctrl+e": ActionChatExternalEditor,
				"ctrl+g":        ActionChatExternalEditor,
				"ctrl+s":        ActionChatStash,
				"ctrl+v":        ActionChatImagePaste,
			},
		},
		{
			Context: ContextAutocomplete,
			Bindings: map[string]Action{
				"tab":    ActionAutocompleteAccept,
				"escape": ActionAutocompleteDismiss,
				"up":     ActionAutocompletePrev,
				"down":   ActionAutocompleteNext,
			},
		},
		{
			Context: ContextSettings,
			Bindings: map[string]Action{
				"escape": ActionConfirmNo,
				"up":     ActionSelectPrevious,
				"down":   ActionSelectNext,
				"k":      ActionSelectPrevious,
				"j":      ActionSelectNext,
				"ctrl+p": ActionSelectPrevious,
				"ctrl+n": ActionSelectNext,
				"space":  ActionSelectAccept,
				"enter":  ActionSettingsClose,
				"/":      ActionSettingsSearch,
				"r":      ActionSettingsRetry,
			},
		},
		{
			Context: ContextConfirmation,
			Bindings: map[string]Action{
				"y":         ActionConfirmYes,
				"n":         ActionConfirmNo,
				"enter":     ActionConfirmYes,
				"escape":    ActionConfirmNo,
				"up":        ActionConfirmPrevious,
				"down":      ActionConfirmNext,
				"tab":       ActionConfirmNextField,
				"space":     ActionConfirmToggle,
				"shift+tab": ActionConfirmCycleMode,
				"ctrl+e":    ActionConfirmToggleExplanation,
				"ctrl+d":    ActionPermissionToggleDebug,
			},
		},
		{
			Context: ContextTabs,
			Bindings: map[string]Action{
				"tab":       ActionTabsNext,
				"shift+tab": ActionTabsPrevious,
				"right":     ActionTabsNext,
				"left":      ActionTabsPrevious,
			},
		},
		{
			Context: ContextTranscript,
			Bindings: map[string]Action{
				"ctrl+e": ActionTranscriptToggleShowAll,
				"ctrl+c": ActionTranscriptExit,
				"escape": ActionTranscriptExit,
				"q":      ActionTranscriptExit,
			},
		},
		{
			Context: ContextHistorySearch,
			Bindings: map[string]Action{
				"ctrl+r": ActionHistorySearchNext,
				"escape": ActionHistorySearchAccept,
				"tab":    ActionHistorySearchAccept,
				"ctrl+c": ActionHistorySearchCancel,
				"enter":  ActionHistorySearchExecute,
			},
		},
		{
			Context: ContextTask,
			Bindings: map[string]Action{
				"ctrl+b": ActionTaskBackground,
			},
		},
		{
			Context: ContextThemePicker,
			Bindings: map[string]Action{
				"ctrl+t": ActionThemeToggleSyntaxHighlighting,
			},
		},
		{
			Context: ContextScroll,
			Bindings: map[string]Action{
				"pageup":       ActionScrollPageUp,
				"pagedown":     ActionScrollPageDown,
				"wheelup":      ActionScrollLineUp,
				"wheeldown":    ActionScrollLineDown,
				"ctrl+home":    ActionScrollTop,
				"ctrl+end":     ActionScrollBottom,
				"ctrl+shift+c": ActionSelectionCopy,
			},
		},
		{
			Context: ContextHelp,
			Bindings: map[string]Action{
				"escape": ActionHelpDismiss,
			},
		},
		{
			Context: ContextAttachments,
			Bindings: map[string]Action{
				"right":     ActionAttachmentsNext,
				"left":      ActionAttachmentsPrevious,
				"backspace": ActionAttachmentsRemove,
				"delete":    ActionAttachmentsRemove,
				"down":      ActionAttachmentsExit,
				"escape":    ActionAttachmentsExit,
			},
		},
		{
			Context: ContextFooter,
			Bindings: map[string]Action{
				"up":     ActionFooterUp,
				"ctrl+p": ActionFooterUp,
				"down":   ActionFooterDown,
				"ctrl+n": ActionFooterDown,
				"right":  ActionFooterNext,
				"left":   ActionFooterPrevious,
				"enter":  ActionFooterOpenSelected,
				"escape": ActionFooterClearSelection,
			},
		},
		{
			Context: ContextMessageSelector,
			Bindings: map[string]Action{
				"up":         ActionMessageSelectorUp,
				"down":       ActionMessageSelectorDown,
				"k":          ActionMessageSelectorUp,
				"j":          ActionMessageSelectorDown,
				"ctrl+p":     ActionMessageSelectorUp,
				"ctrl+n":     ActionMessageSelectorDown,
				"ctrl+up":    ActionMessageSelectorTop,
				"shift+up":   ActionMessageSelectorTop,
				"ctrl+down":  ActionMessageSelectorBottom,
				"shift+down": ActionMessageSelectorBottom,
				"enter":      ActionMessageSelectorSelect,
			},
		},
		{
			Context: ContextDiffDialog,
			Bindings: map[string]Action{
				"escape": ActionDiffDismiss,
				"left":   ActionDiffPrevSource,
				"right":  ActionDiffNextSource,
				"up":     ActionDiffPreviousFile,
				"down":   ActionDiffNextFile,
				"enter":  ActionDiffViewDetails,
			},
		},
		{
			Context: ContextModelPicker,
			Bindings: map[string]Action{
				"left":  ActionModelPickerDecreaseEffort,
				"right": ActionModelPickerIncreaseEffort,
			},
		},
		{
			Context: ContextSelect,
			Bindings: map[string]Action{
				"up":     ActionSelectPrevious,
				"down":   ActionSelectNext,
				"j":      ActionSelectNext,
				"k":      ActionSelectPrevious,
				"ctrl+n": ActionSelectNext,
				"ctrl+p": ActionSelectPrevious,
				"enter":  ActionSelectAccept,
				"escape": ActionSelectCancel,
			},
		},
		{
			Context: ContextPlugin,
			Bindings: map[string]Action{
				"space": ActionPluginToggle,
				"i":     ActionPluginInstall,
			},
		},
	}
}
