// Vue key for a dashboard item inside a fieldset.
//
// Actions and other items use separate prefixes, so an action binding id can
// never collide with the title of a sibling display or directory. Action keys
// include the rendered title as well as the binding id: an entity action that
// is expanded once per entity has a unique binding id, and ActionButton does
// not update its title from props, so a templated title that changes (for
// example "Open {{ .CurrentEntity.state }}") must remount the button. The
// pair is JSON encoded because binding ids and titles may contain ":".
export function dashboardComponentKey (component) {
  const bindingId = component?.action?.bindingId

  if (bindingId) {
    return 'action:' + JSON.stringify([bindingId, component.title ?? ''])
  }

  return 'item:' + (component?.title || component?.type || '')
}
