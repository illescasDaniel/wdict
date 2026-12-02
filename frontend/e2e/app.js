import { readFileSync } from 'node:fs';

const runtimeStub = readFileSync(new URL('./wails-runtime-stub.js', import.meta.url), 'utf8');

// Opens the built app with the Wails runtime replaced by the stub. scenario is the lookup
// results the stub returns, as { results: { en, es, fr } }; omit it for the default spelling-only word.
export async function openApp(page, { scenario = null, language = 'en', appearance = 'light' } = {}) {
  await page.route('**/wails/runtime.js', (route) =>
    route.fulfill({ contentType: 'text/javascript', body: runtimeStub }),
  );
  await page.addInitScript(
    ([s, lang, theme]) => {
      globalThis.__wdictScenario = s ?? undefined;
      localStorage.setItem('wdict-language', lang);
      localStorage.setItem('wdict-appearance', theme);
    },
    [scenario, language, appearance],
  );
  await page.goto('/');
}
