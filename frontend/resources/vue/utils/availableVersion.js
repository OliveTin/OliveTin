// The server reports these placeholders instead of a version when there is nothing to offer.
const NO_NEW_VERSION_VALUES = ['', 'none', 'version-parse-failure', 'you-are-using-a-dev-build']

export function newVersionToShow (initResponse) {
  if (!initResponse?.showNewVersions) {
    return ''
  }

  const availableVersion = initResponse.availableVersion || ''

  if (NO_NEW_VERSION_VALUES.includes(availableVersion)) {
    return ''
  }

  return availableVersion
}

export function releaseUrlForVersion (version) {
  return `https://github.com/OliveTin/OliveTin/releases/tag/${encodeURIComponent(version)}`
}
