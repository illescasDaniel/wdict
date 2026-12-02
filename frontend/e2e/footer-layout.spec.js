import { expect, test } from '@playwright/test';
import { openApp } from './app.js';

// Footer position, scrolling, focus and the language popup at a desktop and a narrow width.
const sizes = [
  { width: 1024, height: 768 },
  { width: 360, height: 620 },
];

for (const size of sizes) {
  for (const screen of ['lookup', 'dictionaries']) {
    test(`given_${size.width}px_when_${screen}_then_footer_scrolls_and_popups_stay_in_view`, async ({ page }) => {
      // given
      await page.setViewportSize(size);
      await openApp(page);
      await expect(page.locator('footer .menu-trigger').first()).toBeVisible();
      if (screen === 'dictionaries') await page.locator('header button').click();

      // when: a marker far below the fold is focused after scrolling to the end
      const layout = await page.evaluate(() => {
        const main = document.querySelector('main');
        const footer = document.querySelector('footer');
        // The scrolling box is the nearest ancestor of main with overflow auto (main grows with its content).
        let scroller = main;
        while (scroller && !['auto', 'scroll'].includes(getComputedStyle(scroller).overflowY)) scroller = scroller.parentElement;
        const marker = document.createElement('button');
        marker.textContent = 'End of long content';
        marker.style.marginTop = '1200px';
        main.append(marker);
        scroller.scrollTop = scroller.scrollHeight;
        const f = footer.getBoundingClientRect();
        const m = marker.getBoundingClientRect();
        const out = {
          scrollable: scroller.scrollHeight > scroller.clientHeight,
          scrollTop: scroller.scrollTop,
          footerBottom: f.bottom,
          viewportBottom: innerHeight,
          footerTop: f.top,
          footerVisible: f.top >= 0 && f.bottom <= innerHeight,
          markerTop: m.top,
          markerBottom: m.bottom,
          mainTop: scroller.getBoundingClientRect().top,
          horizontalOverflow: document.documentElement.scrollWidth > innerWidth,
        };
        marker.focus();
        out.focused = document.activeElement === marker && m.top >= out.mainTop && m.bottom <= out.footerTop;
        marker.remove();
        return out;
      });

      // then
      expect(layout.scrollable).toBe(true);
      expect(layout.scrollTop).toBeGreaterThan(0);
      expect(Math.abs(layout.footerBottom - layout.viewportBottom)).toBeLessThan(1);
      expect(layout.footerVisible).toBe(true);
      expect(layout.markerBottom).toBeLessThanOrEqual(layout.footerTop);
      expect(layout.markerTop).toBeGreaterThanOrEqual(layout.mainTop);
      expect(layout.focused).toBe(true);
      expect(layout.horizontalOverflow).toBe(false);

      // when: keyboard reaches the language trigger, then the appearance control
      const languageTrigger = page.locator('footer .menu-trigger').first();
      await languageTrigger.focus();
      await expect(languageTrigger).toBeFocused();
      await page.keyboard.press('Tab');
      expect(
        await page.evaluate(() => document.activeElement.closest('[data-menu]')?.dataset.menu),
      ).toBe('appearance');

      // when: the language popup opens
      await page.locator('[data-menu="language"] .menu-trigger').click();
      const popup = await page.evaluate(() => {
        const p = document.querySelector('[data-menu="language"] .popup');
        const r = p.getBoundingClientRect();
        const t = document.querySelector('[data-menu="language"] .menu-trigger').getBoundingClientRect();
        const f = document.querySelector('footer').getBoundingClientRect();
        const top = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
        return {
          inViewport: r.left >= 0 && r.right <= innerWidth && r.top >= 0,
          // The popup opens above its trigger. The trigger sits inside the footer, so the popup
          // overlaps the footer's top padding by a few pixels; that is the design, not clipping.
          above: r.bottom <= t.top + 1,
          topmost: p.contains(top),
          footerHeight: f.height,
          overflow: document.documentElement.scrollWidth > innerWidth,
        };
      });

      // then
      expect(popup.inViewport).toBe(true);
      expect(popup.above).toBe(true);
      expect(popup.topmost).toBe(true);
      expect(popup.overflow).toBe(false);
      expect(popup.footerHeight).toBeLessThan(70);
      await page.locator('[data-menu="language"] .menu-trigger').click();
    });
  }
}
