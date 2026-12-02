import { expect, test } from '@playwright/test';
import { openApp } from './app.js';

// A long Spanish entry at 320 px in light and dark themes. Senses stay in the card, do not
// overlap, and the playback button is reachable by Tab.
const meanings = Array.from({ length: 6 }, (_, i) => ({
  PartOfSpeech: 'Sustantivo masculino con una denominación extraordinariamente larga',
  SenseGroup: 'g1',
  Definitions: [
    i === 0
      ? 'Una definición larga con supercalifragilisticexpialidocioussupercalifragilisticexpialidocious que debe envolver correctamente en una pantalla estrecha.'
      : 'Sentido ' + (i + 1),
  ],
}));
const scenario = {
  results: {
    es: {
      Status: 'found',
      Origin: 'offline',
      Entries: [
        {
          Headword: 'touch',
          Language: 'es',
          Pronunciations: [{ Text: '[ˈtowtʃ]' }],
          Source: { Name: 'Example', URL: 'https://example.com', LicenseURL: 'https://example.com/license' },
          Meanings: meanings,
        },
      ],
    },
  },
};

for (const theme of ['light', 'dark']) {
  test(`given_long_entry_at_320px_when_${theme}_then_senses_fit_without_overlap_and_playback_is_reachable_by_tab`, async ({ page }) => {
    // given
    await page.setViewportSize({ width: 320, height: 720 });
    await openApp(page, { scenario, language: 'es', appearance: theme });
    await page.locator('#query').fill('touch');
    await page.locator('#query').press('Enter');
    await expect(page.locator('article section li').first()).toBeVisible();

    // when
    const layout = await page.evaluate(() => {
      const article = document.querySelector('article');
      const main = document.querySelector('main');
      const section = article.querySelector('section');
      const nodes = [...section.querySelectorAll('h3,li')];
      const bounds = section.getBoundingClientRect();
      return {
        theme: document.documentElement.dataset.theme,
        lists: section.querySelectorAll('ol').length,
        items: section.querySelectorAll('li').length,
        overflow:
          document.documentElement.scrollWidth > innerWidth ||
          main.scrollWidth > main.clientWidth ||
          article.scrollWidth > article.clientWidth,
        clipped: nodes.some((n) => {
          const r = n.getBoundingClientRect();
          return r.left < bounds.left - 1 || r.right > bounds.right + 1 || n.scrollWidth > n.clientWidth + 1;
        }),
        overlap: nodes.some((n, i) => i && n.getBoundingClientRect().top < nodes[i - 1].getBoundingClientRect().bottom - 1),
      };
    });

    // then
    expect(layout).toEqual({ theme, lists: 1, items: 6, overflow: false, clipped: false, overlap: false });

    // when: switch the theme the way the user does
    await page.locator('[data-menu="appearance"] .menu-trigger').click();
    await page.locator(`[data-mode="${theme}"]`).click();

    // then: the playback button is reached by Tab from the search field
    await page.locator('#query').focus();
    let reached = false;
    for (let i = 0; i < 12 && !reached; i++) {
      await page.keyboard.press('Tab');
      reached = await page.evaluate(() => document.activeElement.classList.contains('play-button'));
    }
    expect(reached).toBe(true);
  });
}
