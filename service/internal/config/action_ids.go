package config

// DuplicateActionID is an ID that more than one action has, with those
// actions in config order.
type DuplicateActionID struct {
	ID      string
	Actions []*Action
}

// DuplicateActionIDs returns every ID that more than one action has, in the
// order each ID first appears in the config. Only an id set in the config can
// be shared: an action without one is given an ID that no other action has
// (see assignStableActionIDs). An inline dashboard action with the id of
// another action refers to that action, and is not added as a second one.
//
// None of the actions with a shared ID can be told apart by it, so they are
// all disabled, rather than letting one silently replace another.
func (cfg *Config) DuplicateActionIDs() []DuplicateActionID {
	byID := make(map[string][]*Action)
	order := make([]string, 0)

	for _, action := range cfg.Actions {
		order = appendActionByID(byID, order, action)
	}

	return duplicatesInOrder(byID, order)
}

func appendActionByID(byID map[string][]*Action, order []string, action *Action) []string {
	if action == nil || action.ID == "" {
		return order
	}

	if _, seen := byID[action.ID]; !seen {
		order = append(order, action.ID)
	}

	byID[action.ID] = append(byID[action.ID], action)

	return order
}

func duplicatesInOrder(byID map[string][]*Action, order []string) []DuplicateActionID {
	out := make([]DuplicateActionID, 0)

	for _, id := range order {
		if len(byID[id]) > 1 {
			out = append(out, DuplicateActionID{ID: id, Actions: byID[id]})
		}
	}

	return out
}

// DuplicateActionIDSet returns the IDs that more than one action has.
func (cfg *Config) DuplicateActionIDSet() map[string]bool {
	out := make(map[string]bool)

	for _, duplicate := range cfg.DuplicateActionIDs() {
		out[duplicate.ID] = true
	}

	return out
}
