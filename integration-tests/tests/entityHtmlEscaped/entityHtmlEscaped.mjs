import { describe, it, before, after, afterEach } from 'mocha'
import { expect } from 'chai'
import { By } from 'selenium-webdriver'
import {
  getRootAndWait,
  takeScreenshotOnFailure,
  waitForDashboardLoaded,
} from '../../lib/elements.js'

describe('config: entityHtmlEscaped', function () {
  before(async function () {
    await runner.start('entityHtmlEscaped')
  })

  after(async () => {
    await runner.stop()
  })

  afterEach(function () {
    takeScreenshotOnFailure(this.currentTest, webdriver)
  })

  it('shows entity HTML as text inside display components by default', async function () {
    await getRootAndWait()
    await webdriver.get(runner.baseUrl() + 'dashboards/Html%20Display%20Dashboard')
    await waitForDashboardLoaded()

    const markup = await webdriver.findElements(By.css('.display.test-html-display .content'))
    expect(markup).to.have.length(0, 'Entity HTML should not be rendered as markup')

    const display = await webdriver.findElement(By.css('.display.test-html-display'))
    const text = await display.getText()
    expect(text).to.contain('<div class="content">entity-html-test</div>')
  })
})
