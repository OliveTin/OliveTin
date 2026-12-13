import test from 'node:test'
import assert from 'node:assert/strict'
import { decodeHtmlEntities, glyphLooksLikeHtml, resolveTextGlyph } from './actionIconGlyphHelpers.mjs'

test('decodeHtmlEntities decodes named entity icons as plain glyph text', () => {
  assert.equal(decodeHtmlEntities('&laquo;'), '\u00ab')
  assert.equal(decodeHtmlEntities('&rarr;'), '\u2192')
  assert.equal(decodeHtmlEntities('&laquo; next &rarr;'), '\u00ab next \u2192')
})

test('decoded named entity icons are not treated as HTML markup', () => {
  const decodedGlyph = decodeHtmlEntities('&rarr;')

  assert.equal(glyphLooksLikeHtml(decodedGlyph), false)
})

test('decodeHtmlEntities keeps existing numeric entity icon support', () => {
  assert.equal(decodeHtmlEntities('&#x1f4a9;'), '\ud83d\udca9')
  assert.equal(decodeHtmlEntities('&#128190;'), '\ud83d\udcbe')
})

test('resolveTextGlyph keeps HTML icons from config as HTML', () => {
  assert.deepEqual(resolveTextGlyph('<img src="/custom-webui/icon.png" />'), {
    isHtml: true,
    content: '<img src="/custom-webui/icon.png" />'
  })
})

test('resolveTextGlyph shows entity icons as decoded text', () => {
  assert.deepEqual(resolveTextGlyph('&#x1f4a9;'), { isHtml: false, content: '\ud83d\udca9' })
})

test('resolveTextGlyph does not turn escaped markup back into HTML', () => {
  const escaped = '&lt;img src=x onerror=alert(1)&gt;'

  assert.deepEqual(resolveTextGlyph(escaped), {
    isHtml: false,
    content: '<img src=x onerror=alert(1)>'
  })

  const escapedInsideHtml = '<span>&lt;img src=/custom-webui/x onerror=alert(1)&gt;</span>'

  assert.deepEqual(resolveTextGlyph(escapedInsideHtml), {
    isHtml: true,
    content: escapedInsideHtml
  })
})
