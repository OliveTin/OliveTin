// Vue key for a dashboard item inside a fieldset.
//
// Actions, titled items and untitled items use separate prefixes, so an action
// binding id, a title and a type name can never collide. Action keys include
// the rendered title as well as the binding id: an entity action that is
// expanded once per entity has a unique binding id, and ActionButton does not
// update its title from props, so a templated title that changes (for example
// "Open {{ .CurrentEntity.state }}") must remount the button. The pair is JSON
// encoded because binding ids and titles may contain ":".
export function dashboardComponentKey (component) {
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
// A repeat is encoded as a JSON pair, which cannot match a plain key because
// plain keys always start with a prefix, so a title such as "Status#1" cannot
// collide with the second "Status". Keys are computed in one pass per list.
export function keyedDashboardComponents (components = []) {
  const seen = new Map()

  return components.map((component) => {
    const key = dashboardComponentKey(component)
    const occurrence = seen.get(key) ?? 0
    seen.set(key, occurrence + 1)

    return {
      key: occurrence === 0 ? key : JSON.stringify([key, occurrence]),
      component
    }
  })
}
