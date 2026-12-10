// Vue key for a dashboard item inside a fieldset.
//
// Actions, titled items and untitled items use separate prefixes, so an action
// binding id, a title and a type name can never collide. Action keys include
// the rendered title as well as the binding id: an entity action that is
// expanded once per entity has a unique binding id, and ActionButton does not
// update its title from props, so a templated title that changes (for example
// "Open {{ .CurrentEntity.state }}") must remount the button. The pair is JSON
// encoded because binding ids and titles may contain ":".
function baseKey (component) {
  const bindingId = component?.action?.bindingId

  if (bindingId) {
    return 'action:' + JSON.stringify([bindingId, component.title ?? ''])
  }

  if (component?.title) {
    return 'title:' + component.title
  }

  return 'type:' + (component?.type ?? '')
}

// The same item can be listed more than once in a fieldset (for example the
// same entity action referenced twice), so repeats are numbered by occurrence.
export function dashboardComponentKey (component, index = 0, siblings = []) {
  const key = baseKey(component)
  let occurrence = 0

  for (let i = 0; i < index && i < siblings.length; i++) {
    if (baseKey(siblings[i]) === key) {
      occurrence++
    }
  }

  return occurrence === 0 ? key : key + '#' + occurrence
}
