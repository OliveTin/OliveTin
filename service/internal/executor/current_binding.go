package executor

import (
	acl "github.com/OliveTin/OliveTin/internal/acl"
	authpublic "github.com/OliveTin/OliveTin/internal/auth/authpublic"
	config "github.com/OliveTin/OliveTin/internal/config"
)

// CurrentBindingForLogEntry returns the binding a log entry belongs to, as it
// is configured now. A log entry keeps the binding it ran with, and a log
// loaded from disk carries whatever was saved in the file, so neither can be
// trusted for permission checks after the config changes. It returns nil once
// the action (or its entity) has been removed.
func (e *Executor) CurrentBindingForLogEntry(entry *InternalLogEntry) *ActionBinding {
	if entry == nil || entry.Binding == nil {
		return nil
	}

	return e.currentBindingByID(entry.Binding.ID)
}

func (e *Executor) currentBindingByID(id string) *ActionBinding {
	binding := e.FindBindingByID(id)
	if binding == nil || binding.Action == nil {
		return nil
	}

	return binding
}

// IsLogEntryAllowed reports whether the user may see a log entry's output,
// checked against the action's current ACLs.
func (e *Executor) IsLogEntryAllowed(cfg *config.Config, user *authpublic.AuthenticatedUser, entry *InternalLogEntry) bool {
	if user == nil {
		return false
	}

	binding := e.CurrentBindingForLogEntry(entry)

	return binding != nil && acl.IsAllowedLogs(cfg, user, binding.Action)
}
