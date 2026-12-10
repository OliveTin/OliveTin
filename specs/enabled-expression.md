# Spec: Enabled expressions

This spec describes how an action's enabled expression decides whether the action may run.

---

## 1. Evaluation

An action may have an enabled expression: a template evaluated against the entity the action is bound to.

- An action with no enabled expression is always enabled.
- The action is enabled when the expression produces `true` (in any letter case) or a non-zero whole number.
- Any other result, an empty result, or an expression that fails to parse or evaluate makes the action disabled. A broken expression never enables an action.

---

## 2. Dashboard

The dashboard shows an action as available to run only when the user has permission to run it and its enabled expression makes it enabled. Otherwise the button is shown disabled.

---

## 3. Enforcement

The enabled expression is checked again every time the action is about to run, against the entity's current state, using the same rules as the dashboard.

- This applies to every way an action can start: the web interface, every API method that starts or restarts an action, and system runs such as schedules, startup, watched files, calendars, webhooks and triggers from other actions.
- When the action is disabled, the command is not run. The execution is recorded as blocked, with a message saying that the enabled expression disabled it.
- The check happens after the permission check, so a user without permission to run the action is refused for that reason first.
