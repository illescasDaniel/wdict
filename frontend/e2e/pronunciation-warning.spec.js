import { expect, test } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import { readFileSync } from 'node:fs';

const runtimeStub = readFileSync(new URL('./wails-runtime-stub.js', import.meta.url), 'utf8');

test.beforeEach(async ({ page }) => {
  await page.route('**/wails/runtime.js', (route) =>
    route.fulfill({ contentType: 'text/javascript', body: runtimeStub }),
  );
});

// Opens the app with the given language and theme, and looks up "car" so the spelling-only
// entry (warning icon next to the play button) is shown.
async function lookUpSpellingOnlyWord(page, { language = 'en', appearance = 'light' } = {}) {
  await page.addInitScript(
    ([lang, theme]) => {
      localStorage.setItem('wdict-language', lang);
      localStorage.setItem('wdict-appearance', theme);
    },
    [language, appearance],
  );
  await page.goto('/');
  await page.locator('#query').fill('car');
  await page.locator('#query').press('Enter');
  const icon = page.locator('.warning-icon').first();
  await expect(icon).toBeVisible();
  return icon;
}

test('given_spelling_only_word_when_icon_hovered_then_tooltip_shows_and_hides_on_leave', async ({ page }) => {
  // given
  const icon = await lookUpSpellingOnlyWord(page);
  const tip = page.locator('.warning-tip').first();
  await expect(tip).toBeHidden();
  // when
  await icon.hover();
  // then
  await expect(tip).toBeVisible();
  // when
  await page.mouse.move(0, 0);
  // then
  await expect(tip).toBeHidden();
});

test('given_spelling_only_word_when_icon_focused_then_tooltip_shows_and_is_described', async ({ page }) => {
  // given
  const icon = await lookUpSpellingOnlyWord(page);
  const tip = page.locator('.warning-tip').first();
  // when
  await icon.focus();
  // then
  await expect(tip).toBeVisible();
  await expect(icon).toHaveAttribute('tabindex', '0');
  const describedBy = await icon.getAttribute('aria-describedby');
  await expect(page.locator(`[id="${describedBy}"]`)).toHaveText(await tip.innerText());
  // when
  await page.locator('#query').focus();
  // then
  await expect(tip).toBeHidden();
});

for (const language of ['en', 'es', 'fr', 'de']) {
  test(`given_spelling_only_word_when_viewed_at_320px_in_${language}_then_tooltip_stays_inside_and_no_horizontal_scroll`, async ({ page }) => {
    // given
    await page.setViewportSize({ width: 320, height: 640 });
    const icon = await lookUpSpellingOnlyWord(page, { language });
    const tip = page.locator('.warning-tip').first();
    // when
    await icon.hover();
    // then
    await expect(tip).toBeVisible();
    const box = await tip.boundingBox();
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(320);
    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    );
    expect(overflow).toBeLessThanOrEqual(0);
  });
}

for (const appearance of ['light', 'dark']) {
  test(`given_spelling_only_word_when_axe_runs_in_${appearance}_theme_then_no_violations_in_the_warning_region`, async ({ page }) => {
    // given
    await lookUpSpellingOnlyWord(page, { appearance });
    // when
    const results = await new AxeBuilder({ page })
      .include('article')
      .withTags(['wcag2a', 'wcag2aa', 'wcag21aa'])
      .analyze();
    // then
    expect(results.violations.map((v) => v.id)).toEqual([]);
  });
}
