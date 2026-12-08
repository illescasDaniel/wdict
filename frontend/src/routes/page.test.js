import {
  render,
  fireEvent,
  screen,
  waitFor,
  cleanup,
} from "@testing-library/svelte";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { chooseAppearance, chooseLanguage } from "./menu-helpers.js";
import Page from "./+page.svelte";
import { call, onLookupResult } from "../lib-api.js";
import userEvent from "@testing-library/user-event";
vi.mock("../lib-api.js", () => ({
  call: vi.fn(),
  onLookupResult: vi.fn(async () => () => {}),
}));
const dictionary = {
  ID: "one",
  Name: "English dictionary",
  DownloadBytes: 1000000,
  Installed: false,
  License: "CC BY-SA",
  Source: {
    AdditionalURLs: ["https://example.com"],
    LicenseURL: "https://example.com/license",
  },
};
const entry = {
  Headword: "hello",
  Meanings: [{ PartOfSpeech: "noun", Definitions: ["a greeting"] }],
  Source: {
    Name: "Example",
    Attribution: "Example contributors",
    URL: "https://example.com",
    LicenseURL: "https://example.com/license",
  },
};
let resultHandler;
let fakeSearch = 0;
function mockBackend(implementation) {
  call.mockImplementation(async (method, ...args) => {
    const id = String(++fakeSearch);
    const value = await implementation(method, ...args);
    if (
      method === "Lookup" &&
      value &&
      typeof value === "object" &&
      value.Status
    ) {
      queueMicrotask(() => {
        resultHandler?.({
          SearchID: id,
          Query: args[0],
          Language: "en",
          Result: value,
        });
        for (const language of ["es", "fr", "de"]) {
          resultHandler?.({
            SearchID: id,
            Query: args[0],
            Language: language,
            Result: {
              Status:
                value.Status === "invalid_query" ? "invalid_query" : "not_found",
            },
          });
        }
      });
      return id;
    }
    return value;
  });
}
beforeEach(() => {
  resultHandler = undefined;
  onLookupResult.mockImplementation(async (handler) => {
    resultHandler = handler;
    return () => {};
  });
  call.mockReset();
  mockBackend(async (method) =>
    method === "Dictionaries"
      ? [dictionary]
      : method === "Progress"
        ? {}
        : null,
  );
});
afterEach(() => cleanup());
describe("lookup and offline dictionary UI", () => {
  it.each([false, true])(
    "given_legacy_cache_when_displayed_then_missing_attribution_is_noted (stale=%s)",
    async (stale) => {
      const legacy = {
        ...entry,
        Source: { ...entry.Source, LicenseURL: "javascript:alert(1)" },
      };
      mockBackend(async (method) =>
        method === "Lookup"
          ? {
              Status: "found",
              Entries: [legacy],
              Origin: "disk_cache",
              Stale: stale,
            }
          : method === "Dictionaries"
            ? [dictionary]
            : {},
      );
      render(Page);
      await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
      await screen.findByText("a greeting");
      expect(
        screen.getByText(
          "Source or license information unavailable for this cached entry.",
        ),
      ).toBeTruthy();
      expect(
        screen.getByRole("link", { name: "Source" }).getAttribute("href"),
      ).toBe("https://example.com/");
      expect(screen.queryByRole("link", { name: "License" })).toBeNull();
    },
  );
  it("given_legacy_cache_when_next_search_fails_then_previous_result_retains_attribution_notice", async () => {
    let failed = false;
    const legacy = { ...entry, Source: { ...entry.Source, URL: "" } };
    mockBackend(async (method) =>
      method === "Lookup"
        ? failed
          ? { Status: "source_unavailable" }
          : { Status: "found", Entries: [legacy], Origin: "disk_cache" }
        : method === "Dictionaries"
          ? [dictionary]
          : {},
    );
    render(Page);
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await screen.findByText("a greeting");
    failed = true;
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await screen.findByText(/Previous result for/);
    expect(screen.getByText("a greeting")).toBeTruthy();
    expect(
      screen.getByText(
        "Source or license information unavailable for this cached entry.",
      ),
    ).toBeTruthy();
    expect(
      screen.getByRole("link", { name: "License" }).getAttribute("href"),
    ).toBe("https://example.com/license");
    expect(screen.queryByRole("link", { name: "Source" })).toBeNull();
  });
  it("given_app_start_when_window_opens_then_no_requests_are_sent_and_network_notice_is_shown", async () => {
    // given
    // when
    render(Page);
    await screen.findByText(/cache miss|saved entry cannot answer/i);
    // then
    expect(
      call.mock.calls.some(
        ([name]) => name === "Lookup" || name === "Download",
      ),
    ).toBe(false);
  });
  it("given_both_languages_when_results_arrive_then_they_are_shown_independently", async () => {
    mockBackend(async (method) =>
      method === "Dictionaries"
        ? [dictionary]
        : method === "Progress"
          ? {}
          : method === "Lookup"
            ? "search-1"
            : null,
    );
    render(Page);
    await fireEvent.input(screen.getByLabelText(/word or phrase/i), {
      target: { value: "casa" },
    });
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await waitFor(() => expect(call).toHaveBeenCalledWith("Lookup", "casa"));
    resultHandler({
      SearchID: "search-1",
      Query: "casa",
      Language: "es",
      Result: {
        Status: "found",
        Origin: "offline",
        Entries: [
          {
            ...entry,
            Headword: "casa",
            Meanings: [{ Definitions: ["Una vivienda"] }],
          },
        ],
      },
    });
    await screen.findByText("Una vivienda");
    expect(screen.getByText(/Searching English/)).toBeTruthy();
    resultHandler({
      SearchID: "search-1",
      Query: "casa",
      Language: "en",
      Result: { Status: "source_unavailable" },
    });
    await screen.findByRole("button", { name: "Retry English" });
    expect(screen.getByText(/English online lookup unavailable/)).toBeTruthy();
    expect(screen.getByText("Una vivienda")).toBeTruthy();
  });
  it("given_spanish_found_and_english_missing_when_results_arrive_then_no_error_is_shown", async () => {
    mockBackend(async (method) =>
      method === "Dictionaries"
        ? [dictionary]
        : method === "Progress"
          ? {}
          : method === "Lookup"
            ? "diccionario"
            : null,
    );
    render(Page);
    await fireEvent.input(screen.getByLabelText(/word or phrase/i), {
      target: { value: "diccionario" },
    });
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await waitFor(() =>
      expect(call).toHaveBeenCalledWith("Lookup", "diccionario"),
    );
    resultHandler({
      SearchID: "diccionario",
      Language: "en",
      Result: { Status: "not_found" },
    });
    resultHandler({
      SearchID: "diccionario",
      Language: "es",
      Result: {
        Status: "found",
        Origin: "offline",
        Entries: [
          {
            ...entry,
            Headword: "diccionario",
            Language: "es",
            Meanings: [{ Definitions: ["Libro de palabras"] }],
          },
        ],
      },
    });
    await screen.findByText("Libro de palabras");
    expect(screen.queryByText(/English online lookup unavailable/)).toBeNull();
    expect(screen.queryByRole("button", { name: "Retry English" })).toBeNull();
  });
  it("given_silent_502_and_spanish_result_when_looking_up_then_no_english_error_is_shown", async () => {
    mockBackend(async (method) =>
      method === "Dictionaries"
        ? [dictionary]
        : method === "Progress"
          ? {}
          : method === "Lookup"
            ? "silent-502"
            : null,
    );
    render(Page);
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await waitFor(() => expect(call).toHaveBeenCalledWith("Lookup", ""));
    resultHandler({
      SearchID: "silent-502",
      Language: "en",
      Result: { Status: "silent_unavailable" },
    });
    resultHandler({
      SearchID: "silent-502",
      Language: "es",
      Result: {
        Status: "found",
        Origin: "offline",
        Entries: [
          {
            ...entry,
            Headword: "diccionario",
            Language: "es",
            Meanings: [{ Definitions: ["Libro de palabras"] }],
          },
        ],
      },
    });
    await screen.findByText("Libro de palabras");
    expect(screen.queryByText(/English online lookup unavailable/)).toBeNull();
    expect(screen.queryByRole("button", { name: "Retry English" })).toBeNull();
  });
  it("given_only_silent_errors_when_search_finishes_then_no_failure_or_false_not_found_is_shown", async () => {
    mockBackend(async (method) =>
      method === "Dictionaries"
        ? [dictionary]
        : method === "Progress"
          ? {}
          : method === "Lookup"
            ? "both-502"
            : null,
    );
    render(Page);
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await waitFor(() => expect(call).toHaveBeenCalledWith("Lookup", ""));
    resultHandler({
      SearchID: "both-502",
      Language: "en",
      Result: { Status: "silent_unavailable" },
    });
    resultHandler({
      SearchID: "both-502",
      Language: "es",
      Result: { Status: "silent_unavailable" },
    });
    resultHandler({ SearchID: "both-502", Language: "fr", Result: { Status: "silent_unavailable" } });
    resultHandler({ SearchID: "both-502", Language: "de", Result: { Status: "silent_unavailable" } });
    await screen.findByText("No definitions available right now.");
    expect(screen.queryByText(/No entry found/)).toBeNull();
    expect(screen.queryByText(/online lookup unavailable/)).toBeNull();
  });
  it("given_retry_pending_when_other_language_returns_then_both_remain_usable", async () => {
    mockBackend(async (method) =>
      method === "Dictionaries"
        ? [dictionary]
        : method === "Progress"
          ? {}
          : method === "Lookup"
            ? "retry-test"
            : method === "RetryLanguage"
              ? new Promise(() => {})
              : null,
    );
    render(Page);
    await fireEvent.input(screen.getByLabelText(/word or phrase/i), {
      target: { value: "casa" },
    });
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await waitFor(() => expect(call).toHaveBeenCalledWith("Lookup", "casa"));
    resultHandler({
      SearchID: "retry-test",
      Language: "en",
      Result: { Status: "source_unavailable" },
    });
    await fireEvent.click(
      await screen.findByRole("button", { name: "Retry English" }),
    );
    resultHandler({
      SearchID: "retry-test",
      Language: "es",
      Result: {
        Status: "found",
        Origin: "offline",
        Entries: [
          {
            ...entry,
            Language: "es",
            Headword: "casa",
            Meanings: [{ Definitions: ["vivienda"] }],
          },
        ],
      },
    });
    await screen.findByText("vivienda");
    expect(screen.getByText(/Searching English/)).toBeTruthy();
  });
  it("given_two_found_outcomes_when_search_completes_then_both_languages_are_labelled", async () => {
    mockBackend(async (method) =>
      method === "Dictionaries"
        ? [dictionary]
        : method === "Progress"
          ? {}
          : method === "Lookup"
            ? "both"
            : null,
    );
    render(Page);
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await waitFor(() => expect(call).toHaveBeenCalledWith("Lookup", ""));
    resultHandler({
      SearchID: "both",
      Language: "en",
      Result: {
        Status: "found",
        Origin: "online",
        Entries: [{ ...entry, Language: "en" }],
      },
    });
    resultHandler({
      SearchID: "both",
      Language: "es",
      Result: {
        Status: "found",
        Origin: "offline",
        Entries: [
          {
            ...entry,
            Language: "es",
            Headword: "hola",
            Meanings: [{ Definitions: ["saludo"] }],
          },
        ],
      },
    });
    await screen.findByText("saludo");
    expect(screen.getByText(/English · hello/)).toBeTruthy();
    expect(screen.getByText(/Spanish · hola/)).toBeTruthy();
    expect(screen.getAllByRole("link", { name: "Source" })).toHaveLength(2);
    expect(screen.getAllByRole("link", { name: "License" })).toHaveLength(2);
  });
  it("given_one_missing_and_one_unavailable_when_search_completes_then_unavailable_is_shown", async () => {
    mockBackend(async (method) =>
      method === "Dictionaries"
        ? [dictionary]
        : method === "Progress"
          ? {}
          : method === "Lookup"
            ? "missing"
            : null,
    );
    render(Page);
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await waitFor(() => expect(call).toHaveBeenCalledWith("Lookup", ""));
    resultHandler({
      SearchID: "missing",
      Language: "en",
      Result: { Status: "not_found" },
    });
    resultHandler({
      SearchID: "missing",
      Language: "es",
      Result: { Status: "source_unavailable" },
    });
    resultHandler({ SearchID: "missing", Language: "fr", Result: { Status: "not_found" } });
    resultHandler({ SearchID: "missing", Language: "de", Result: { Status: "not_found" } });
    await screen.findByText(/The dictionary is unavailable/);
    expect(screen.queryByText(/No entry found/)).toBeNull();
  });
  it("given_listener_is_pending_when_search_submitted_then_waits_for_registration", async () => {
    let activate;
    onLookupResult.mockImplementation(
      (handler) =>
        new Promise((resolve) => {
          activate = () => {
            resultHandler = handler;
            resolve(() => {});
          };
        }),
    );
    mockBackend(async (method) =>
      method === "Dictionaries"
        ? [dictionary]
        : method === "Progress"
          ? {}
          : method === "Lookup"
            ? "ready"
            : null,
    );
    render(Page);
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    expect(call.mock.calls.some(([method]) => method === "Lookup")).toBe(false);
    activate();
    await waitFor(() => expect(call).toHaveBeenCalledWith("Lookup", ""));
  });
  it("given_new_search_when_old_event_arrives_then_it_is_ignored", async () => {
    let n = 0;
    mockBackend(async (method) =>
      method === "Dictionaries"
        ? [dictionary]
        : method === "Progress"
          ? {}
          : method === "Lookup"
            ? String(++n)
            : null,
    );
    render(Page);
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await waitFor(() => expect(n).toBe(1));
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await waitFor(() => expect(n).toBe(2));
    resultHandler({
      SearchID: "1",
      Language: "en",
      Result: { Status: "found", Origin: "online", Entries: [entry] },
    });
    resultHandler({
      SearchID: "2",
      Language: "es",
      Result: {
        Status: "found",
        Origin: "online",
        Entries: [
          {
            ...entry,
            Headword: "hola",
            Meanings: [{ Definitions: ["saludo"] }],
          },
        ],
      },
    });
    await screen.findByText("saludo");
    expect(screen.queryByText("a greeting")).toBeNull();
  });
  it("given_failed_retry_when_call_rejects_then_unavailable_returns", async () => {
    mockBackend(async (method) =>
      method === "Dictionaries"
        ? [dictionary]
        : method === "Progress"
          ? {}
          : method === "Lookup"
            ? "retry-fail"
            : method === "RetryLanguage"
              ? Promise.reject(Error("failed"))
              : null,
    );
    render(Page);
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await waitFor(() => expect(call).toHaveBeenCalledWith("Lookup", ""));
    resultHandler({
      SearchID: "retry-fail",
      Language: "en",
      Result: { Status: "source_unavailable" },
    });
    resultHandler({
      SearchID: "retry-fail",
      Language: "es",
      Result: { Status: "not_found" },
    });
    resultHandler({ SearchID: "retry-fail", Language: "fr", Result: { Status: "not_found" } });
    resultHandler({ SearchID: "retry-fail", Language: "de", Result: { Status: "not_found" } });
    await fireEvent.click(
      await screen.findByRole("button", { name: "Retry English" }),
    );
    await screen.findByText(/The dictionary is unavailable/);
    expect(screen.queryByText("Searching…")).toBeNull();
  });
  it("given_retry_from_previous_search_when_it_arrives_then_it_is_ignored", async () => {
    let next = 0;
    mockBackend(async (method) =>
      method === "Dictionaries"
        ? [dictionary]
        : method === "Progress"
          ? {}
          : method === "Lookup"
            ? String(++next)
            : method === "RetryLanguage"
              ? new Promise(() => {})
              : null,
    );
    render(Page);
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await waitFor(() => expect(next).toBe(1));
    resultHandler({
      SearchID: "1",
      Language: "en",
      Result: { Status: "source_unavailable" },
    });
    await fireEvent.click(
      await screen.findByRole("button", { name: "Retry English" }),
    );
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await waitFor(() => expect(next).toBe(2));
    resultHandler({
      SearchID: "1",
      Language: "en",
      Result: { Status: "found", Origin: "online", Entries: [entry] },
    });
    resultHandler({
      SearchID: "2",
      Language: "es",
      Result: {
        Status: "found",
        Origin: "online",
        Entries: [
          {
            ...entry,
            Headword: "hola",
            Meanings: [{ Definitions: ["saludo"] }],
          },
        ],
      },
    });
    await screen.findByText("saludo");
    expect(screen.queryByText("a greeting")).toBeNull();
  });
  it("given_metadata_failure_when_dictionary_opened_then_error_can_be_retried", async () => {
    // given
    let failed = true;
    mockBackend(async (method) => {
      if (method === "Dictionaries" && failed) throw Error("unavailable");
      return method === "Dictionaries" ? [dictionary] : {};
    });
    render(Page);
    // when
    await fireEvent.click(
      screen.getByRole("button", { name: "Offline content" }),
    );
    await screen.findByText("Unable to load dictionary information.");
    failed = false;
    await fireEvent.click(
      screen.getByRole("button", {
        name: "Retry loading dictionary information",
      }),
    );
    // then
    await screen.findByText("English dictionary");
    expect(
      screen.queryByText("Unable to load dictionary information."),
    ).toBeNull();
  });
  it("given_successful_lookup_when_next_entry_is_missing_then_previous_result_remains", async () => {
    // given
    mockBackend(async (method) =>
      method === "Dictionaries"
        ? [dictionary]
        : method === "Progress"
          ? {}
          : method === "Lookup"
            ? { Status: "found", Entries: [entry], Origin: "online" }
            : null,
    );
    // when
    render(Page);
    await fireEvent.input(screen.getByLabelText(/word or phrase/i), {
      target: { value: "hello" },
    });
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await screen.findByText("a greeting");
    mockBackend(async (method) =>
      method === "Lookup"
        ? { Status: "not_found" }
        : method === "Dictionaries"
          ? [dictionary]
          : {},
    );
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await screen.findByText(/No entry found/);
    // then
    expect(screen.getByText("a greeting")).toBeTruthy();
  });
  it("given_pending_lookup_when_newer_lookup_completes_then_old_response_is_ignored", async () => {
    // given
    let resolveFirst;
    mockBackend((method) =>
      method === "Dictionaries"
        ? Promise.resolve([dictionary])
        : method === "Progress"
          ? Promise.resolve({})
          : method === "Lookup"
            ? new Promise((r) => {
                if (!resolveFirst) resolveFirst = r;
                else r({ Status: "found", Entries: [entry], Origin: "online" });
              })
            : Promise.resolve(),
    );
    // when
    render(Page);
    let input = screen.getByLabelText(/word or phrase/i);
    await fireEvent.input(input, { target: { value: "first" } });
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await fireEvent.input(input, { target: { value: "second" } });
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await screen.findByText("a greeting");
    resolveFirst({ Status: "not_found" });
    // then
    await waitFor(() =>
      expect(screen.queryByText(/No entry found/)).toBeNull(),
    );
  });
  it("given_download_failure_when_user_starts_install_then_retry_is_available", async () => {
    // given
    mockBackend(async (method) =>
      method === "Dictionaries"
        ? [dictionary]
        : method === "Progress"
          ? {}
          : method === "Download"
            ? Promise.reject(Error("network"))
            : null,
    );
    // when
    render(Page);
    await fireEvent.click(
      screen.getByRole("button", { name: "Offline content" }),
    );
    await screen.findByText("English dictionary");
    await fireEvent.click(screen.getByRole("button", { name: "Download" }));
    await screen.findByText(/Couldn’t install/);
    expect(
      await screen.findByRole("button", { name: "Try again" }),
    ).toBeTruthy();
    // then
    expect(call.mock.calls.some(([name]) => name === "Download")).toBe(true);
  });
  it("given_previous_result_when_lookup_fails_then_error_and_previous_result_are_shown", async () => {
    // given
    let status = "found";
    mockBackend(async (method) =>
      method === "Dictionaries"
        ? [dictionary]
        : method === "Progress"
          ? {}
          : method === "Lookup"
            ? status === "found"
              ? { Status: status, Entries: [entry], Origin: "online" }
              : { Status: status }
            : null,
    );
    // when
    render(Page);
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await screen.findByText("a greeting");
    status = "invalid_query";
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await screen.findByText(/Enter a word or phrase of up to/);
    status = "source_unavailable";
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await screen.findByText(/dictionary is unavailable/);
    // then
    expect(screen.getByText("a greeting")).toBeTruthy();
  });
  it("given_stale_cache_when_provider_fails_then_saved_date_and_attribution_are_shown", async () => {
    // given
    mockBackend(async (method) =>
      method === "Dictionaries"
        ? [dictionary]
        : method === "Progress"
          ? {}
          : method === "Lookup"
            ? {
                Status: "found",
                Entries: [entry],
                Origin: "disk_cache",
                Stale: true,
                FetchedAt: "2026-10-01T00:00:00Z",
              }
            : null,
    );
    // when
    render(Page);
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await screen.findByText(/Stale saved result/);
    // then
    expect(screen.getByText(/Example contributors/)).toBeTruthy();
  });
  it("given_download_in_progress_when_user_searches_then_lookup_works_and_install_completes", async () => {
    // given
    let finish;
    let installed = false;
    let downloading = false;
    mockBackend((method) => {
      if (method === "Dictionaries")
        return Promise.resolve([{ ...dictionary, Installed: installed }]);
      if (method === "Progress")
        return Promise.resolve(
          downloading
            ? { State: "downloading", BytesRead: 500000, TotalBytes: 1000000 }
            : {},
        );
      if (method === "Download") {
        downloading = true;
        return new Promise((resolve) => {
          finish = () => {
            installed = true;
            downloading = false;
            resolve();
          };
        });
      }
      if (method === "Lookup")
        return Promise.resolve({
          Status: "found",
          Entries: [entry],
          Origin: "online",
        });
    });
    // when
    render(Page);
    await fireEvent.click(
      screen.getByRole("button", { name: "Offline content" }),
    );
    await screen.findByText("English dictionary");
    await fireEvent.click(screen.getByRole("button", { name: "Download" }));
    expect(
      screen.getByRole("progressbar", { name: "Dictionary download" }),
    ).toBeTruthy();
    await fireEvent.click(screen.getByRole("button", { name: "← Look up" }));
    await fireEvent.input(screen.getByLabelText(/word or phrase/i), {
      target: { value: "hello" },
    });
    await fireEvent.submit(
      screen.getByLabelText(/word or phrase/i).closest("form"),
    );
    await screen.findByText("a greeting");
    finish();
    await fireEvent.click(
      screen.getByRole("button", { name: "Offline content" }),
    );
    // then
    await screen.findByText("Ready to use offline.");
  });
  it("given_pending_download_when_progress_response_is_empty_then_download_remains_active", async () => {
    // given
    let finish;
    mockBackend((method) => {
      if (method === "Dictionaries") return Promise.resolve([dictionary]);
      if (method === "Progress") return Promise.resolve({});
      if (method === "Download")
        return new Promise((resolve) => {
          finish = resolve;
        });
      return Promise.resolve();
    });
    // when
    render(Page);
    await fireEvent.click(
      screen.getByRole("button", { name: "Offline content" }),
    );
    await screen.findByText("English dictionary");
    await fireEvent.click(screen.getByRole("button", { name: "Download" }));
    await fireEvent.click(screen.getByRole("button", { name: "← Look up" }));
    await fireEvent.click(
      screen.getByRole("button", { name: "Offline content" }),
    );
    await waitFor(() =>
      expect(
        screen.getByRole("progressbar", { name: "Dictionary download" }),
      ).toBeTruthy(),
    );
    expect(screen.queryByRole("button", { name: "Download" })).toBeNull();
    // then
    expect(
      call.mock.calls.filter(([name]) => name === "Download"),
    ).toHaveLength(1);
    finish();
  });
  it("given_provider_markup_when_result_is_rendered_then_it_remains_plain_text", async () => {
    // given
    const malicious = {
      ...entry,
      Meanings: [{ Definitions: ["<img src=x onerror=alert(1)>"] }],
    };
    mockBackend(async (method) =>
      method === "Dictionaries"
        ? [dictionary]
        : method === "Progress"
          ? {}
          : method === "Lookup"
            ? { Status: "found", Entries: [malicious], Origin: "online" }
            : null,
    );
    // when
    render(Page);
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await screen.findByText("<img src=x onerror=alert(1)>");
    // then
    expect(document.querySelector("img")).toBeNull();
  });
  it("given_pending_lookup_when_using_keyboard_then_navigation_remains_available", async () => {
    // given
    let finish;
    mockBackend((method) =>
      method === "Dictionaries"
        ? Promise.resolve([dictionary])
        : method === "Progress"
          ? Promise.resolve({})
          : method === "Lookup"
            ? new Promise((resolve) => {
                finish = resolve;
              })
            : Promise.resolve(),
    );
    const user = userEvent.setup();
    // when
    render(Page);
    const input = screen.getByLabelText(/word or phrase/i);
    expect(document.activeElement).toBe(input);
    await user.type(input, "hello{Enter}");
    await screen.findByText("Searching…");
    await user.tab();
    expect(document.activeElement).toBe(
      screen.getByRole("button", { name: "Look up" }),
    );
    await user.tab({ shift: true });
    await user.tab({ shift: true });
    expect(document.activeElement).toBe(
      screen.getByRole("button", { name: "Offline content" }),
    );
    await user.keyboard("{Enter}");
    // then
    await screen.findByText("English dictionary");
    finish({ Status: "found", Entries: [entry], Origin: "online" });
  });
});

describe("compact senses", () => {
  const grouped = {
    ...entry,
    Meanings: Array.from({ length: 6 }, (_, i) => ({
      PartOfSpeech: "noun",
      SenseGroup: "section-1",
      Definitions: [i === 5 ? "<b>duplicate</b>" : `sense ${i + 1}`],
    })),
  };
  it("given_confirmed_senses_when_displayed_then_one_ordered_list_preserves_text_and_adds_no_calls", async () => {
    // given
    mockBackend(async (method) =>
      method === "Lookup"
        ? {
            Status: "found",
            Entries: [grouped, { ...grouped, Headword: "other" }],
            Origin: "offline",
          }
        : method === "Dictionaries"
          ? [dictionary]
          : {},
    );
    // when
    render(Page);
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await screen.findAllByText("<b>duplicate</b>");
    // then
    const articles = Array.from(document.querySelectorAll("article")).filter(
      (article) => article.querySelector("section"),
    );
    expect(articles).toHaveLength(2);
    for (const article of articles) {
      expect(article.querySelectorAll("section")).toHaveLength(1);
      expect(article.querySelectorAll("h3")).toHaveLength(1);
      expect(
        Array.from(article.querySelectorAll("li"), (li) =>
          li.textContent.trim(),
        ),
      ).toEqual([
        "sense 1",
        "sense 2",
        "sense 3",
        "sense 4",
        "sense 5",
        "<b>duplicate</b>",
      ]);
      expect(article.querySelector("b")).toBeNull();
    }
    expect(call.mock.calls.filter(([name]) => name === "Lookup")).toHaveLength(
      1,
    );
    expect(
      call.mock.calls.filter(([name]) => /Play|Download|Retry/.test(name)),
    ).toHaveLength(0);
  });
  it("given_grouped_and_legacy_senses_when_a_later_search_fails_then_previous_result_keeps_groups_and_attribution", async () => {
    // given
    let failed = false;
    const mixed = {
      ...grouped,
      Meanings: [
        ...grouped.Meanings,
        { PartOfSpeech: "noun", Definitions: ["legacy"] },
        { PartOfSpeech: " ", SenseGroup: "section-1", Definitions: ["blank"] },
      ],
    };
    mockBackend(async (method) =>
      method === "Lookup"
        ? failed
          ? { Status: "source_unavailable" }
          : { Status: "found", Entries: [mixed], Origin: "disk_cache" }
        : method === "Dictionaries"
          ? [dictionary]
          : {},
    );
    render(Page);
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await screen.findByText("legacy");
    expect(document.querySelectorAll("article section")).toHaveLength(3);
    expect(document.querySelectorAll("article h3")).toHaveLength(2);
    // when
    failed = true;
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await screen.findByText(/Previous result for/);
    // then
    expect(document.querySelectorAll("article section")).toHaveLength(3);
    expect(document.querySelectorAll("article h3")).toHaveLength(2);
    expect(document.querySelector("article .source").textContent).toContain(
      "Example contributors",
    );
    expect(call.mock.calls.filter(([name]) => name === "Lookup")).toHaveLength(
      2,
    );
  });
});

describe("appearance", () => {
  let media, listener;
  beforeEach(() => {
    localStorage.clear();
    media = {
      matches: false,
      addEventListener: vi.fn((_, fn) => {
        listener = fn;
      }),
      removeEventListener: vi.fn(),
    };
    vi.stubGlobal(
      "matchMedia",
      vi.fn(() => media),
    );
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    localStorage.clear();
  });
  it("given_no_valid_preference_when_system_changes_then_system_tracks_device", async () => {
    // given
    localStorage.setItem("wdict-appearance", "invalid");
    // when
    render(Page);
    // then
    expect(
      screen.getByRole("button", { name: "Appearance: System" }),
    ).toBeTruthy();
    expect(document.documentElement.dataset.theme).toBe("light");
    listener({ matches: true });
    expect(document.documentElement.dataset.theme).toBe("dark");
  });
  it("given_explicit_selection_when_system_changes_and_app_reopens_then_selection_is_restored", async () => {
    // given
    render(Page);
    // when
    await chooseAppearance("Dark");
    listener({ matches: false });
    // then
    expect(document.documentElement.dataset.theme).toBe("dark");
    cleanup();
    render(Page);
    expect(
      screen.getByRole("button", { name: "Appearance: Dark" }),
    ).toBeTruthy();
    expect(document.documentElement.dataset.theme).toBe("dark");
    await chooseAppearance("Light");
    expect(document.documentElement.dataset.theme).toBe("light");
    await chooseAppearance("System");
    listener({ matches: true });
    expect(document.documentElement.dataset.theme).toBe("dark");
  });
  it("given_unreadable_storage_when_app_opens_then_system_is_selected", () => {
    // given
    const read = vi
      .spyOn(Storage.prototype, "getItem")
      .mockImplementation(() => {
        throw Error("denied");
      });
    // when
    render(Page);
    // then
    expect(
      screen.getByRole("button", { name: "Appearance: System" }),
    ).toBeTruthy();
    read.mockRestore();
  });
  it("given_storage_failure_when_mode_changes_then_session_remains_usable", async () => {
    // given
    const save = vi
      .spyOn(Storage.prototype, "setItem")
      .mockImplementation(() => {
        throw Error("denied");
      });
    render(Page);
    // when
    await chooseAppearance("Dark");
    // then
    expect(document.documentElement.dataset.theme).toBe("dark");
    save.mockRestore();
  });
  it("given_footer_when_keyboard_selects_mode_and_navigates_then_selection_remains", async () => {
    // given
    const user = userEvent.setup();
    render(Page);
    // when
    screen.getByRole("button", { name: "Appearance: System" }).focus();
    await user.keyboard("{ArrowDown}{ArrowUp}{Enter}");
    await user.click(screen.getByRole("button", { name: "Offline content" }));
    // then
    expect(
      screen.getByRole("button", { name: "Appearance: Dark" }),
    ).toBeTruthy();
    expect(document.documentElement.dataset.theme).toBe("dark");
  });
});

describe("result order", () => {
  const precedes = (first, second) =>
    Boolean(
      first.compareDocumentPosition(second) & Node.DOCUMENT_POSITION_FOLLOWING,
    );
  const foundBothLanguages = () => {
    resultHandler({
      SearchID: "order",
      Language: "en",
      Result: { Status: "found", Origin: "online", Entries: [entry] },
    });
    resultHandler({
      SearchID: "order",
      Language: "es",
      Result: {
        Status: "found",
        Origin: "offline",
        Entries: [
          {
            ...entry,
            Language: "es",
            Headword: "hola",
            Meanings: [{ Definitions: ["saludo"] }],
          },
        ],
      },
    });
  };
  beforeEach(() => {
    localStorage.clear();
    mockBackend(async (method) =>
      method === "Dictionaries"
        ? [dictionary]
        : method === "Progress"
          ? {}
          : method === "Lookup"
            ? "order"
            : null,
    );
  });
  afterEach(() => localStorage.clear());
  it("given_english_interface_and_both_results_found_when_displayed_then_english_precedes_spanish", async () => {
    // given
    render(Page);
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await waitFor(() => expect(call).toHaveBeenCalledWith("Lookup", ""));
    // when
    foundBothLanguages();
    await screen.findByText("saludo");
    // then
    expect(
      precedes(screen.getByText(/· hello/), screen.getByText(/· hola/)),
    ).toBe(true);
  });
  it("given_both_results_found_when_interface_switches_to_spanish_then_spanish_precedes_english_without_new_lookup", async () => {
    // given
    render(Page);
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await waitFor(() => expect(call).toHaveBeenCalledWith("Lookup", ""));
    foundBothLanguages();
    await screen.findByText("saludo");
    const lookupsBefore = call.mock.calls.filter(
      ([name]) => name === "Lookup",
    ).length;
    // when
    await chooseLanguage("es");
    // then
    await waitFor(() =>
      expect(
        precedes(screen.getByText(/· hola/), screen.getByText(/· hello/)),
      ).toBe(true),
    );
    expect(call.mock.calls.filter(([name]) => name === "Lookup")).toHaveLength(
      lookupsBefore,
    );
  });
  it.each([
    ["0.6.0", "v0.6.0"],
    ["dev", "dev"],
  ])(
    "given_backend_version_when_footer_renders_then_label_is_shown (%s)",
    async (version, label) => {
      // given
      mockBackend(async (method) =>
        method === "Version"
          ? version
          : method === "Dictionaries"
            ? [dictionary]
            : {},
      );
      // when
      render(Page);
      // then
      expect(await screen.findByText(label)).toBeTruthy();
    },
  );
  it("given_version_call_fails_when_footer_renders_then_no_label_is_shown", async () => {
    // given
    mockBackend(async (method) => {
      if (method === "Version") throw new Error("boom");
      return method === "Dictionaries" ? [dictionary] : {};
    });
    // when
    render(Page);
    await waitFor(() =>
      expect(call.mock.calls.some(([name]) => name === "Version")).toBe(true),
    );
    // then
    expect(document.querySelector(".version")).toBeNull();
  });
});

describe("grouped records and spelling playback", () => {
  it("given_matching_records_without_ipa_when_displayed_then_one_card_preserves_both_records_and_reads_the_chosen_word", async () => {
    // given
    const source = {
      ID: "wiktionary",
      Name: "Example",
      URL: "https://example.com/Car",
      LicenseURL: "https://example.com/license",
      AdditionalURLs: [],
    };
    const records = ["language", "surname"].map((definition) => ({
      Headword: "Car",
      Language: "en",
      Source: source,
      Meanings: [{ PartOfSpeech: "Proper noun", Definitions: [definition] }],
    }));
    mockBackend(async (method) =>
      method === "Lookup"
        ? { Status: "found", Origin: "offline", Entries: records }
        : method === "PlayPronunciation"
          ? { Message: "Could not synthesise this pronunciation." }
          : method === "Dictionaries"
            ? []
            : null,
    );
    render(Page);
    // when
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await screen.findByText("surname");
    // then
    expect(
      screen.getAllByRole("heading", { name: "English · Car" }),
    ).toHaveLength(1);
    expect(screen.queryByText("Pronunciation unavailable in this source")).toBeNull();
    expect(screen.getAllByText("Pronunciation unavailable in this source. Synthesized from spelling; it may not be correct.")).toHaveLength(1);
    const icon = screen.getByRole("img", { name: "Warning" });
    expect(icon.getAttribute("tabindex")).toBe("0");
    expect(
      document.getElementById(icon.getAttribute("aria-describedby")).textContent,
    ).toBe("Pronunciation unavailable in this source. Synthesized from spelling; it may not be correct.");
    expect(
      screen.getAllByRole("button", { name: "Read word aloud" }),
    ).toHaveLength(1);
    expect(screen.getByRole("button", { name: "Read word aloud" }).title).toBe(
      "Pronunciation unavailable in this source. Synthesized from spelling; it may not be correct.",
    );
    expect(
      document.getElementById(
        screen
          .getByRole("button", { name: "Read word aloud" })
          .getAttribute("aria-describedby"),
      ).textContent,
    ).toBe("Pronunciation unavailable in this source. Synthesized from spelling; it may not be correct.");
    expect(screen.getByText("language").closest("article")).toBe(
      screen.getByText("surname").closest("article"),
    );
    expect(
      call.mock.calls.filter(([method]) => method === "PlayPronunciation"),
    ).toHaveLength(0);
    await fireEvent.click(
      screen.getByRole("button", { name: "Read word aloud" }),
    );
    await waitFor(() =>
      expect(call).toHaveBeenCalledWith(
        "PlayPronunciation",
        expect.objectContaining({
          Mode: "spelling",
          Headword: "Car",
          Language: "en",
        }),
      ),
    );
    expect((await screen.findByRole("alert")).textContent).toContain(
      "Could not synthesize this word. Try again.",
    );
  });
  it("given_spanish_interface_when_pronunciation_is_missing_then_spelling_action_is_localized", async () => {
    // given
    mockBackend(async (method) =>
      method === "Lookup"
        ? { Status: "found", Origin: "offline", Entries: [entry] }
        : method === "Dictionaries"
          ? []
          : null,
    );
    render(Page);
    await chooseLanguage("es");
    // when
    await fireEvent.click(screen.getByRole("button", { name: "Buscar" }));
    // then
    expect(await screen.findByText("Pronunciación no disponible en esta fuente. Sintetizada a partir de la ortografía; puede no ser correcta.")).toBeTruthy();
    expect(screen.getByRole("img", { name: "Advertencia" })).toBeTruthy();
    expect(
      screen.getByRole("button", { name: "Leer palabra en voz alta" }),
    ).toBeTruthy();
  });
  it("given_french_interface_when_pronunciation_is_missing_then_warning_is_french", async () => {
    // given
    localStorage.clear();
    mockBackend(async (method) =>
      method === "Lookup"
        ? { Status: "found", Origin: "offline", Entries: [entry] }
        : method === "Dictionaries"
          ? []
          : null,
    );
    render(Page);
    await chooseLanguage("fr");
    // when
    await fireEvent.click(screen.getByRole("button", { name: "Rechercher" }));
    // then
    expect(await screen.findByText("Prononciation indisponible dans cette source. Synthétisée à partir de l’orthographe ; elle peut ne pas être exacte.")).toBeTruthy();
    expect(screen.getByRole("img", { name: "Avertissement" })).toBeTruthy();
  });
  it("given_spelling_only_word_when_icon_is_focused_or_hovered_then_warning_text_is_linked_and_shown", async () => {
    // given
    localStorage.clear();
    mockBackend(async (method) =>
      method === "Lookup"
        ? { Status: "found", Origin: "offline", Entries: [entry] }
        : method === "Dictionaries"
          ? []
          : null,
    );
    render(Page);
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await screen.findByText("Pronunciation unavailable in this source. Synthesized from spelling; it may not be correct.");
    const icon = screen.getByRole("img", { name: "Warning" });
    const wrap = icon.closest(".warning");
    // when
    icon.focus();
    // then
    expect(document.activeElement).toBe(icon);
    expect(wrap.querySelector("svg")).not.toBeNull();
    expect(icon.getAttribute("aria-describedby")).toMatch(/^spelling-note-/);
    // when
    icon.blur();
    await fireEvent.mouseEnter(wrap);
    // then the text stays linked (visibility itself is CSS :hover/:focus-within, a manual check)
    expect(
      document.getElementById(icon.getAttribute("aria-describedby")).textContent,
    ).toBe("Pronunciation unavailable in this source. Synthesized from spelling; it may not be correct.");
  });
  it("given_transcription_based_entry_when_displayed_then_no_warning_icon", async () => {
    // given
    localStorage.clear();
    mockBackend(async (method) =>
      method === "Lookup"
        ? {
            Status: "found",
            Origin: "offline",
            Entries: [
              {
                ...entry,
                Pronunciations: [{ Text: "/həˈloʊ/", Label: "🇺🇸", LabelTitle: "General American" }],
              },
            ],
          }
        : method === "Dictionaries"
          ? []
          : null,
    );
    render(Page);
    // when
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    await screen.findByText("/həˈloʊ/");
    // then
    expect(screen.queryByRole("img", { name: "Warning" })).toBeNull();
    expect(document.querySelector(".warning")).toBeNull();
    expect(screen.queryByText("Pronunciation unavailable in this source. Synthesized from spelling; it may not be correct.")).toBeNull();
  });
  // Verbatim Go failure copies (internal/core/playback.go).
  const CopyNoSource =
    "No recording, and eSpeak-NG is not installed. Install eSpeak-NG (or use the AppImage build) to hear this transcription.";
  const CopyNoSynthesis = "Could not synthesise this pronunciation.";
  const pronounced = {
    ...entry,
    Pronunciations: [
      { Text: "/həˈloʊ/", Label: "🇺🇸", LabelTitle: "General American" },
    ],
  };
  it("given_spanish_interface_when_item_playback_copy_is_no_synthesis_then_alert_is_spanish", async () => {
    // given
    localStorage.clear();
    mockBackend(async (method) =>
      method === "Lookup"
        ? { Status: "found", Origin: "offline", Entries: [pronounced] }
        : method === "PlayPronunciation"
          ? { Message: CopyNoSynthesis }
          : method === "Dictionaries"
            ? []
            : null,
    );
    render(Page);
    await chooseLanguage("es");
    await fireEvent.click(screen.getByRole("button", { name: "Buscar" }));
    const play = await screen.findByRole("button", {
      name: "Reproducir la pronunciación — General American",
    });
    // when
    await fireEvent.click(play);
    // then
    expect((await screen.findByRole("alert")).textContent).toBe(
      "No se pudo sintetizar esta pronunciación.",
    );
  });
  it("given_spanish_interface_when_item_playback_copy_is_no_source_then_alert_is_spanish", async () => {
    // given
    localStorage.clear();
    mockBackend(async (method) =>
      method === "Lookup"
        ? { Status: "found", Origin: "offline", Entries: [pronounced] }
        : method === "PlayPronunciation"
          ? { Message: CopyNoSource }
          : method === "Dictionaries"
            ? []
            : null,
    );
    render(Page);
    await chooseLanguage("es");
    await fireEvent.click(screen.getByRole("button", { name: "Buscar" }));
    const play = await screen.findByRole("button", {
      name: "Reproducir la pronunciación — General American",
    });
    // when
    await fireEvent.click(play);
    // then
    expect((await screen.findByRole("alert")).textContent).toBe(
      "No hay grabación y eSpeak-NG no está instalado. Instala eSpeak-NG (o usa la AppImage) para escuchar esta transcripción.",
    );
  });
  it("given_alert_visible_when_language_switches_then_alert_is_retranslated", async () => {
    // given
    localStorage.clear();
    mockBackend(async (method) =>
      method === "Lookup"
        ? { Status: "found", Origin: "offline", Entries: [pronounced] }
        : method === "PlayPronunciation"
          ? { Message: CopyNoSource }
          : method === "Dictionaries"
            ? []
            : null,
    );
    render(Page);
    await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
    const play = await screen.findByRole("button", {
      name: "Play pronunciation — General American",
    });
    await fireEvent.click(play);
    expect((await screen.findByRole("alert")).textContent).toBe(CopyNoSource);
    // when
    await chooseLanguage("es");
    // then
    await waitFor(() =>
      expect(screen.getByRole("alert").textContent).toBe(
        "No hay grabación y eSpeak-NG no está instalado. Instala eSpeak-NG (o usa la AppImage) para escuchar esta transcripción.",
      ),
    );
  });
  it.each([
    ["no_source", CopyNoSource],
    ["no_synthesis", CopyNoSynthesis],
  ])(
    "given_english_interface_when_item_playback_copy_is_%s_then_alert_is_the_go_copy_verbatim",
    async (_, copy) => {
      // given
      localStorage.clear();
      mockBackend(async (method) =>
        method === "Lookup"
          ? { Status: "found", Origin: "offline", Entries: [pronounced] }
          : method === "PlayPronunciation"
            ? { Message: copy }
            : method === "Dictionaries"
              ? []
              : null,
      );
      render(Page);
      await fireEvent.click(screen.getByRole("button", { name: "Look up" }));
      const play = await screen.findByRole("button", {
        name: "Play pronunciation — General American",
      });
      // when
      await fireEvent.click(play);
      // then
      expect((await screen.findByRole("alert")).textContent).toBe(copy);
    },
  );
});
