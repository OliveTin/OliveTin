import assert from 'node:assert/strict'
import test from 'node:test'

import { newVersionToShow, releaseUrlForVersion } from './availableVersion.js'

test('newVersionToShow returns the available version when new versions are shown', () => {
  assert.equal(newVersionToShow({ showNewVersions: true, availableVersion: '3000.24.0' }), '3000.24.0')
})

test('newVersionToShow hides the version when showNewVersions is off', () => {
  assert.equal(newVersionToShow({ showNewVersions: false, availableVersion: '3000.24.0' }), '')
})

test('newVersionToShow hides placeholder values from the server', () => {
  for (const placeholder of ['', 'none', 'version-parse-failure', 'you-are-using-a-dev-build']) {
    assert.equal(newVersionToShow({ showNewVersions: true, availableVersion: placeholder }), '', placeholder)
  }
})

test('newVersionToShow handles a missing init response', () => {
  assert.equal(newVersionToShow(undefined), '')
  assert.equal(newVersionToShow({ showNewVersions: true }), '')
})

test('releaseUrlForVersion links to the GitHub release for that version', () => {
  assert.equal(releaseUrlForVersion('3000.24.0'), 'https://github.com/OliveTin/OliveTin/releases/tag/3000.24.0')
})
