// Stands in for Wails' /wails/runtime.js during browser tests (served by page.route, see app.js).
// The test sets globalThis.__wdictScenario before the page loads. Lookup answers each language
// with scenario.results[language]; languages without a result answer not_found.
const handlers = new Map();
let searches = 0;
const defaultResults = {
  en: {
    Status: "found",
    Origin: "offline",
    Entries: [
      {
        Headword: "car",
        Meanings: [{ PartOfSpeech: "noun", Definitions: ["a road vehicle"] }],
        Pronunciations: [],
        Source: {
          Name: "Example",
          Attribution: "Example contributors",
          URL: "https://example.com",
          LicenseURL: "https://example.com/license",
        },
      },
    ],
  },
};
const scenario = globalThis.__wdictScenario ?? { results: defaultResults };

function emit(name, data) {
  for (const handler of handlers.get(name) ?? []) handler({ data });
}

export const Events = {
  On(name, handler) {
    handlers.set(name, [...(handlers.get(name) ?? []), handler]);
    return () => {};
  },
};

export const Call = {
  ByName(name, ...args) {
    const method = name.split(".").pop();
    if (method === "Dictionaries") return Promise.resolve([]);
    if (method === "Progress") return Promise.resolve({});
    if (method === "Lookup") {
      const id = String(++searches);
      const Query = args[0];
      queueMicrotask(() => {
        for (const Language of ["en", "es", "fr", "de"]) {
          emit("lookup:result", {
            SearchID: id,
            Query,
            Language,
            Result: scenario.results[Language] ?? { Status: "not_found" },
          });
        }
      });
      return Promise.resolve(id);
    }
    return Promise.resolve(null);
  },
};
