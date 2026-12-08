<script>
  import { onMount, tick } from "svelte";
  import {
    createLanguageController,
    interfaceLanguages,
  } from "../language.js";
  let languageController = createLanguageController();
  let interfaceLanguage = "en";
  $: t = (key, options) => {
    interfaceLanguage;
    return languageController.translate(key, options);
  };
  $: languageOrder = [interfaceLanguage, ...interfaceLanguages.filter((language) => language !== interfaceLanguage)];
  const languageKey = (language) => ({ en: "english", es: "spanish", fr: "french", de: "german" })[language] ?? "english";
  function previousGroups(entries, order) {
    const rank = (language) => {
      const index = order.indexOf(language);
      return index < 0 ? order.length : index;
    };
    return groupRecords(entries).sort((a, b) => rank(a.language) - rank(b.language));
  }
  async function changeLanguage(value) {
    await languageController.setLanguage(value);
    interfaceLanguage = languageController.language;
    document.documentElement.lang = interfaceLanguage;
  }
  import { call, onLookupResult, onLookupAlternatives } from "../lib-api.js";
  import { createPlaybackController } from "./playback.js";
  import { compactMeanings } from "./senses.js";
  import {
    groupRecords,
    clusterByPronunciation,
    pronunciationItems,
  } from "./result-groups.js";
  import {
    readAppearance,
    saveAppearance,
    resolveAppearance,
  } from "../appearance.js";
  let appearance = "system";
  let systemDark = false;
  function applyAppearance() {
    document.documentElement.dataset.theme = resolveAppearance(
      appearance,
      systemDark,
    );
  }
  const languages = [
    { value: "en", name: "English" },
    { value: "es", name: "Español" },
    { value: "fr", name: "Français" },
    { value: "de", name: "Deutsch" },
  ];
  const appearanceModes = ["system", "light", "dark"];
  let openMenu = null;
  const menuRoot = (name) => document.querySelector(`[data-menu="${name}"]`);
  async function openPopup(name) {
    openMenu = name;
    await tick();
    const root = menuRoot(name);
    (
      root?.querySelector('[aria-checked="true"]') ??
      root?.querySelector("[role=menuitemradio]")
    )?.focus();
  }
  function closePopup(restoreFocus = true) {
    const name = openMenu;
    openMenu = null;
    if (restoreFocus && name) menuRoot(name)?.querySelector(".menu-trigger")?.focus();
  }
  function toggleMenu(name) {
    if (openMenu === name) closePopup();
    else openPopup(name);
  }
  function triggerKey(event, name) {
    if (event.key !== "ArrowDown") return;
    event.preventDefault();
    if (openMenu !== name) openPopup(name);
  }
  function popupKey(event) {
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      closePopup();
      return;
    }
    if (event.key === "Tab") {
      closePopup();
      return;
    }
    const items = [
      ...event.currentTarget.querySelectorAll("[role=menuitemradio]"),
    ];
    const current = items.indexOf(document.activeElement);
    let next;
    if (event.key === "ArrowDown" || event.key === "ArrowRight")
      next = (current + 1) % items.length;
    else if (event.key === "ArrowUp" || event.key === "ArrowLeft")
      next = (current - 1 + items.length) % items.length;
    else if (event.key === "Home") next = 0;
    else if (event.key === "End") next = items.length - 1;
    else return;
    event.preventDefault();
    items[next]?.focus();
  }
  function outsideClick(event) {
    if (openMenu && !event.target.closest?.(`[data-menu="${openMenu}"]`))
      closePopup(false);
  }
  async function chooseLanguage(value) {
    closePopup();
    await changeLanguage(value);
  }
  function chooseAppearance(value) {
    closePopup();
    selectAppearance(value);
  }
  function selectAppearance(value) {
    appearance = value;
    applyAppearance();
    try {
      saveAppearance(window.localStorage, value);
    } catch {}
  }
  let queryInput;
  let eventReady;
  let alternativesListenerReady = false;
  let query = "",
    page = "lookup",
    busy = false,
    status = "",
    entries = [],
    dictionaries = [],
    results = {},
    alternatives = {},
    attempts = {},
    pendingAlternatives = {},
    activeSearch = "",
    searchQuery = "",
    previousQuery = "",
    buffered = {},
    progress = null,
    downloadActive = false,
    voices = [],
    voiceProgress = null,
    voiceDownloadActive = false,
    voiceError = "",
    voiceErrorID = "",
    refreshSeq = 0,
    error = "",
    errorID = "",
    metadataError = "",
    version = "",
    seq = 0;
  async function refresh() {
    const id = ++refreshSeq;
    try {
      const [nextDictionaries, nextProgress] = await Promise.all([
        call("Dictionaries"),
        call("Progress"),
      ]);
      // Voice-pack information is auxiliary: a failure here must not turn
      // into the dictionary metadata error.
      const [voicesOutcome, voiceProgressOutcome] = await Promise.allSettled([
        call("ListVoices"),
        call("VoiceProgress"),
      ]);
      if (id !== refreshSeq) return;
      dictionaries = nextDictionaries;
      metadataError = "";
      if (
        !downloadActive ||
        nextProgress?.State === "downloading" ||
        nextProgress?.State === "installing"
      )
        progress = nextProgress;
      if (Array.isArray(voicesOutcome.value)) voices = voicesOutcome.value;
      if (voiceProgressOutcome.value !== undefined) {
        if (
          !voiceDownloadActive ||
          voiceProgressOutcome.value?.State === "downloading" ||
          voiceProgressOutcome.value?.State === "installing"
        )
          voiceProgress = voiceProgressOutcome.value;
      }
    } catch (e) {
      if (id !== refreshSeq) return;
      metadataError = "metadataUnavailable";
    }
  }
  onMount(() => {
    let storage;
    try {
      storage = window.localStorage;
    } catch {}
    languageController = createLanguageController(storage);
    interfaceLanguage = languageController.language;
    document.documentElement.lang = interfaceLanguage;
    try {
      appearance = readAppearance(window.localStorage);
    } catch {
      appearance = "system";
    }
    const media = window.matchMedia?.("(prefers-color-scheme: dark)");
    systemDark = media?.matches ?? false;
    const onAppearanceChange = (event) => {
      systemDark = event.matches;
      applyAppearance();
    };
    media?.addEventListener("change", onAppearanceChange);
    applyAppearance();
    queryInput?.focus();
    refresh();
    (async () => {
      try {
        const value = await call("Version");
        if (typeof value === "string") version = value;
      } catch {}
    })();
    let unsubscribe;
    let unsubscribeAlternatives;
    let disposed = false;
    const lookupReady = onLookupResult((outcome) => {
      if (!activeSearch) {
        (buffered[outcome.SearchID] ||= []).push({ kind: "lookup", outcome });
        return;
      }
      if (outcome.SearchID === activeSearch) acceptOutcome(outcome);
    })
      .then((off) => {
        if (disposed) off?.();
        else unsubscribe = off;
        return true;
      })
      .catch(() => false);
    const alternativesReady = Promise.resolve()
      .then(() =>
        onLookupAlternatives((outcome) => {
          if (!activeSearch) {
            (buffered[outcome.SearchID] ||= []).push({
              kind: "alternatives",
              outcome,
            });
            return;
          }
          acceptAlternatives(outcome);
        }),
      )
      .then((off) => {
        if (disposed) off?.();
        else {
          unsubscribeAlternatives = off;
          alternativesListenerReady = true;
        }
      })
      .catch(() => {});
    eventReady = Promise.all([lookupReady, alternativesReady]).then(
      ([ok]) => ok,
    );
    let timer = setInterval(() => {
      if (
        progress?.State === "downloading" ||
        progress?.State === "installing" ||
        voiceProgress?.State === "downloading" ||
        voiceProgress?.State === "installing"
      )
        refresh();
    }, 500);
    return () => {
      clearInterval(timer);
      disposed = true;
      unsubscribe?.();
      unsubscribeAlternatives?.();
      media?.removeEventListener("change", onAppearanceChange);
    };
  });
  function acceptOutcome(outcome) {
    if (outcome.SearchID !== activeSearch) return;
    if (!interfaceLanguages.includes(outcome.Language)) return;
    const attempt = outcome.Attempt ?? attempts[outcome.Language] ?? 1;
    if (attempt !== (attempts[outcome.Language] ?? 1)) return;
    results = { ...results, [outcome.Language]: outcome.Result };
    if (outcome.Result.Status === "not_found") {
      alternatives = {
        ...alternatives,
        [outcome.Language]: {
          Status: alternativesListenerReady ? "loading" : "unavailable",
        },
      };
      const pending = pendingAlternatives[outcome.Language];
      if (pending?.Attempt === attempt) acceptAlternatives(pending);
    } else {
      alternatives = { ...alternatives, [outcome.Language]: null };
    }
    busy = interfaceLanguages.some((language) => !results[language]);
    const values = Object.values(results);
    const found = values.some((v) => v?.Status === "found");
    if (found) {
      entries = values.flatMap((v) => (v?.Status === "found" ? v.Entries : []));
      previousQuery = searchQuery;
      status = "";
    } else if (!busy) {
      status = values.some((v) => v?.Status === "invalid_query")
        ? "invalidQuery"
        : values.some((v) => v?.Status === "source_unavailable")
          ? "sourceUnavailable"
          : values.some((v) => v?.Status === "silent_unavailable")
            ? "silentUnavailable"
            : "notFound";
    }
  }
  function acceptAlternatives(outcome) {
    if (
      outcome.SearchID !== activeSearch ||
      outcome.Query !== searchQuery ||
      !interfaceLanguages.includes(outcome.Language)
    )
      return;
    const attempt = outcome.Attempt ?? 1;
    if (attempt !== (attempts[outcome.Language] ?? 1)) return;
    if (!results[outcome.Language]) {
      pendingAlternatives = {
        ...pendingAlternatives,
        [outcome.Language]: outcome,
      };
      return;
    }
    if (results[outcome.Language].Status !== "not_found") return;
    alternatives = { ...alternatives, [outcome.Language]: outcome };
    pendingAlternatives = { ...pendingAlternatives, [outcome.Language]: null };
  }
  async function lookup() {
    const id = ++seq;
    const submitted = query;
    activeSearch = "";
    buffered = {};
    results = {};
    playback.reset();
    alternatives = {};
    attempts = { en: 1, es: 1, fr: 1, de: 1 };
    pendingAlternatives = {};
    searchQuery = submitted;
    busy = true;
    status = "searching";
    try {
      if (!(await eventReady)) throw new Error("Unable to listen for results");
      if (id !== seq) return;
      const searchID = await call("Lookup", submitted);
      if (id !== seq) return;
      activeSearch = searchID;
      for (const event of buffered[searchID] || []) {
        if (event.kind === "lookup") acceptOutcome(event.outcome);
        else acceptAlternatives(event.outcome);
      }
      buffered = {};
    } catch {
      if (id === seq) {
        busy = false;
        status = "lookupFailed";
      }
    }
  }
  async function retryLanguage(language) {
    const id = activeSearch;
    attempts = { ...attempts, [language]: (attempts[language] ?? 1) + 1 };
    results = { ...results, [language]: null };
    alternatives = { ...alternatives, [language]: null };
    pendingAlternatives = { ...pendingAlternatives, [language]: null };
    busy = true;
    try {
      await call("RetryLanguage", id, searchQuery, language);
    } catch {
      if (id === activeSearch)
        acceptOutcome({
          SearchID: id,
          Language: language,
          Attempt: attempts[language],
          Result: { Status: "source_unavailable" },
        });
    }
  }
  async function download(dictionary) {
    if (downloadActive) return;
    downloadActive = true;
    error = "";
    errorID = dictionary.ID;
    progress = {
      DictionaryID: dictionary.ID,
      State: "downloading",
      BytesRead: 0,
      TotalBytes: dictionary.DownloadBytes,
    };
    try {
      await call("Download", dictionary.ID);
      downloadActive = false;
      await refresh();
    } catch {
      downloadActive = false;
      error = "installationFailed";
      await refresh();
    }
  }
  // Voice-pack download (C7 of the piper-voices page): mirrors the dictionary
  // download pattern with its own separate progress state, so the two kinds
  // cannot interleave. Blocked packs never start a download.
  function voiceState(pack) {
    if (pack.Installed) return "installed";
    if (
      voiceProgress?.DictionaryID === pack.ID &&
      voiceProgress?.State === "downloading"
    )
      return "downloading";
    if (
      voiceProgress?.DictionaryID === pack.ID &&
      voiceProgress?.State === "installing"
    )
      return "installing";
    return "notInstalled";
  }
  // VoicePack.Reason maps to a translation key; for an unknown or empty
  // reason the Go copy (VoicePack.Blocked) is shown verbatim.
  function voiceBlockedKey(reason) {
    if (reason === "python-missing") return "voiceBlockedPythonMissing";
    if (reason === "runtime-first") return "voiceBlockedRuntimeFirst";
    return "";
  }
  async function downloadVoice(pack) {
    if (voiceDownloadActive) return;
    voiceDownloadActive = true;
    voiceError = "";
    voiceErrorID = pack.ID;
    voiceProgress = {
      DictionaryID: pack.ID,
      State: "downloading",
      BytesRead: 0,
      TotalBytes: pack.SizeBytes,
    };
    try {
      await call("DownloadVoicePack", pack.ID);
      voiceDownloadActive = false;
      await refresh();
    } catch {
      voiceDownloadActive = false;
      voiceError = "voiceInstallationFailed";
      await refresh();
    }
  }
  function safeLink(url) {
    try {
      let u = new URL(url);
      return u.protocol === "https:" || u.protocol === "http:" ? u.href : "";
    } catch {
      return "";
    }
  }
  // Pronunciation playback (C7): one always-shown button per transcription
  // item; the controller owns the newest-wins play state.
  const playback = createPlaybackController({ call });
  function playbackKey(entry, entryIndex, position) {
    return `${entryIndex}:${position}:${entry.Headword}:${entry.Language ?? ""}`;
  }
  function playName(t, item) {
    return item.LabelTitle
      ? `${t("playPronunciation")} — ${item.LabelTitle}`
      : t("playPronunciation");
  }
  function playTitle(voice) {
    // Recordings are never downloaded: every result is synthesised, so the
    // hover names the engine (C5 of the piper-voices page for Piper).
    if (voice?.Source === "piper") return `Piper · ${voice.Voice}`;
    return voice?.Voice ? `eSpeak-NG · ${voice.Voice}` : "eSpeak-NG";
  }
  function playSpelling(entry, index, language) {
    playback.play(playbackKey(entry, index, "spelling"), {
      Mode: "spelling",
      Headword: entry.Headword,
      Language: language,
      SkipRecording: true,
    });
  }
  function spellingMessage(message) {
    if (!message) return t("playbackFailed");
    return message.startsWith("No recording")
      ? t("spellingNoSource")
      : t("spellingNoSynthesis");
  }
  // Verbatim Go failure copies (internal/core/playback.go CopyNoSource and
  // CopyNoSynthesis). Matched in full at render time, so the alert follows the
  // interface language; any other message is shown as received.
  const goCopyNoSource =
    "No recording, and eSpeak-NG is not installed. Install eSpeak-NG (or use the AppImage build) to hear this transcription.";
  const goCopyNoSynthesis = "Could not synthesise this pronunciation.";
  function itemMessage(message) {
    if (!message) return t("playbackFailed");
    if (message === goCopyNoSource) return t("playbackNoSource");
    if (message === goCopyNoSynthesis) return t("playbackNoSynthesis");
    return message;
  }
  function playItem(entry, entryIndex, position, language, item) {
    playback.play(playbackKey(entry, entryIndex, position), {
      Text: item.Text,
      Label: item.Label || "",
      LabelTitle: item.LabelTitle || "",
      Language: language,
      AudioURL: item.AudioURL || "",
      SkipRecording: false,
      Headword: entry.Headword,
    });
  }
</script>

<svelte:head><title>wdict</title></svelte:head>
{#snippet pronunciation(entry, index, language)}
  {#if pronunciationItems(entry).length}<p
      class="pronunciation"
      role="group"
      aria-label={t("pronunciation")}
    >
      {#each pronunciationItems(entry) as item, position}{#if position}{" · "}{/if}{#if item.Label}{#if item.LabelTitle}<span
              role="img"
              title={item.LabelTitle}
              aria-label={item.LabelTitle}>{item.Label}</span
            >{:else}{item.Label}{/if}{" "}{/if}{item.Text}<button
          class="play-button"
          class:playing={$playback.playing ===
            playbackKey(entry, index, position)}
          type="button"
          aria-label={playName(t, item)}
          title={playTitle($playback.voices[playbackKey(entry, index, position)])}
          onclick={() => playItem(entry, index, position, language, item)}
          ><svg viewBox="0 0 24 24" aria-hidden="true"
            ><path d="M8 5v14l11-7z" /></svg
          ></button
        >{#if $playback.message?.key === playbackKey(entry, index, position)}<span
            class="playback-message"
            role="alert">{itemMessage($playback.message.text)}</span
          >{/if}{/each}
    </p>{:else}<p class="hint pronunciation-missing">
      <button
        class="play-button"
        class:playing={$playback.playing ===
          playbackKey(entry, index, "spelling")}
        type="button"
        aria-label={t("readWordAloud")}
        aria-describedby={`spelling-note-${language}-${index}`}
        title={t("spellingSynthesized")}
        onclick={() => playSpelling(entry, index, language)}
        ><svg viewBox="0 0 24 24" aria-hidden="true"
          ><path d="M8 5v14l11-7z" /></svg
        ></button
      ><span class="warning"
        ><!-- svelte-ignore a11y_no_noninteractive_tabindex --><span
          class="warning-icon"
          role="img"
          tabindex="0"
          aria-label={t("warning")}
          aria-describedby={`spelling-note-${language}-${index}`}
          ><svg viewBox="0 0 24 24" aria-hidden="true"
            ><path d="M12 3 2 21h20z" /><path d="M12 10v5M12 18v.5" /></svg
          ></span
        ><span class="warning-tip" id={`spelling-note-${language}-${index}`}
          >{t("spellingSynthesized")}</span
        ></span
      >{#if $playback.message?.key === playbackKey(entry, index, "spelling")}<span
          class="playback-message"
          role="alert">{spellingMessage($playback.message.text)}</span
        >{/if}
    </p>{/if}
{/snippet}
<div class="scroll"><main>
  <header>
    <strong>wdict</strong>{#if page === "lookup"}<button
        class="link"
        onclick={() => {
          page = "dictionaries";
          refresh();
        }}>{t("offlineDictionaries")}</button
      >{:else}<button class="link" onclick={() => (page = "lookup")}
        >{t("backLookup")}</button
      >{/if}
  </header>
  {#if page === "lookup"}
    <h1>{t("heading")}</h1>
    <p>{t("intro")}</p>
    <form
      onsubmit={(e) => {
        e.preventDefault();
        lookup();
      }}
    >
      <label for="query">{t("query")}</label>
      <div class="search">
        <input
          id="query"
          bind:this={queryInput}
          bind:value={query}
          placeholder={t("queryPlaceholder")}
          autocomplete="off"
        /><button type="submit">{t("lookup")}</button>
      </div>
    </form>
    <p class="hint">
      {t("privacy")}
    </p>
    {#if status}<div class="notice" role="status">{t(status)}</div>{/if}
    {#each languageOrder as language}
      {#if results[language]?.Status === "found"}
        {#each groupRecords(results[language].Entries) as group}<article>
            <h2>
              {t(languageKey(language))} · {group.headword}
            </h2>
            {#each clusterByPronunciation(group) as cluster}
              {@const first = cluster.records[0]}
              {@const firstIndex = cluster.indexes[0]}
              <div class="record">
                {@render pronunciation(first, firstIndex, language)}
                <p class="hint">
                  {results[language].Stale
                    ? t("staleResult")
                    : results[language].Origin === "offline"
                      ? t("offlineResult")
                      : results[language].Origin === "online"
                        ? t("onlineResult")
                        : t("savedResult")}{results[language].FetchedAt &&
                  results[language].Origin !== "offline"
                    ? " · " +
                      new Date(results[language].FetchedAt).toLocaleDateString(
                        interfaceLanguage,
                      )
                    : ""}
                </p>
                {#each cluster.records as entry}
                {#each compactMeanings(entry.Meanings) as meaning}<section>
                    {#if meaning.PartOfSpeech?.trim()}<h3>
                        {meaning.PartOfSpeech}
                      </h3>{/if}
                    <ol>
                      {#each meaning.Definitions as definition}<li>
                          {definition}
                        </li>{/each}
                    </ol>
                  </section>{/each}
                {/each}
                <p class="source">
                  {t("source")}: {first.Source.Name}
                  {first.Source.Attribution || ""}
                  {#if safeLink(first.Source.URL)}
                    · <a
                      href={safeLink(first.Source.URL)}
                      target="_blank"
                      rel="noreferrer">{t("source")}</a
                    >{/if}
                  {#if safeLink(first.Source.LicenseURL)}
                    · <a
                      href={safeLink(first.Source.LicenseURL)}
                      target="_blank"
                      rel="noreferrer">{t("license")}</a
                    >{/if}
                  {#each first.Source.AdditionalURLs || [] as url}{#if safeLink(url)}
                      · <a href={safeLink(url)} target="_blank" rel="noreferrer"
                        >{t("moreInformation")}</a
                      >{/if}{/each}
                </p>
                {#if !safeLink(first.Source?.URL) || !safeLink(first.Source?.LicenseURL)}
                  <p class="hint">{t("missingAttribution")}</p>
                {/if}
              </div>{/each}
          </article>{/each}
      {:else if results[language]?.Status === "source_unavailable"}
        <p class="error">
          {t("languageUnavailable", {
            language: t(languageKey(language)),
          })}
          <button onclick={() => retryLanguage(language)}
            >{t("retryLanguage", {
              language: t(languageKey(language)),
            })}</button
          >
        </p>
      {:else if results[language]?.Status === "not_found"}
        <article class="alternative-section">
          <h2>{t(languageKey(language))}</h2>
          <p>{t("noDefinition")}</p>
          {#if alternatives[language]?.Status === "loading"}
            <p role="status">{t("checkingAlternatives")}</p>
          {:else if alternatives[language]?.Status === "timed_out"}
            <p role="status">{t("alternativesTimedOut")}</p>
            {#if language === "de"}
              <button onclick={() => retryLanguage(language)}
                >{t("retryLanguage", {
                  language: t(languageKey(language)),
                })}</button
              >
            {/if}
          {:else if alternatives[language]?.Status === "unavailable"}
            <p role="status">
              {t("alternativesUnavailable")}
              {#if dictionaries.some((dictionary) => dictionary.Language === language && !dictionary.Installed)}
                {t("alternativesNeedDictionary")}
              {/if}
            </p>
            {#if language === "de"}
              <button onclick={() => retryLanguage(language)}
                >{t("retryLanguage", {
                  language: t(languageKey(language)),
                })}</button
              >
            {/if}
          {:else if alternatives[language]?.Status === "ready"}
            {#if alternatives[language].BaseForms?.length}
              <div class="alternative-group">
                <strong>{t("possibleBaseForms")}</strong>
                <div class="alternative-buttons">
                  {#each alternatives[language].BaseForms as candidate}
                    <button
                      class="alternative-button"
                      type="button"
                      onclick={() => {
                        query = candidate;
                        lookup();
                      }}>{candidate}</button
                    >
                  {/each}
                </div>
              </div>
            {/if}
            {#if alternatives[language].Spelling?.length}
              <div class="alternative-group">
                <strong>{t("didYouMean")}</strong>
                <div class="alternative-buttons">
                  {#each alternatives[language].Spelling as candidate}
                    <button
                      class="alternative-button"
                      type="button"
                      onclick={() => {
                        query = candidate;
                        lookup();
                      }}>{candidate}</button
                    >
                  {/each}
                </div>
              </div>
            {/if}
            {#if !alternatives[language].BaseForms?.length && !alternatives[language].Spelling?.length}
              <p>{t("noAlternatives")}</p>
            {/if}
          {/if}
        </article>
      {:else if busy && !results[language]}
        <p role="status">
          {t("searchingLanguage", {
            language: t(languageKey(language)),
          })}
        </p>
      {/if}
    {/each}
    {#if !Object.values(results).some((v) => v?.Status === "found") && entries.length}
      {#each previousGroups(entries, languageOrder) as group}<article>
          <h2>
            {interfaceLanguages.includes(group.language) ? t(languageKey(group.language)) + " · " : ""}{group.headword}
          </h2>
          {#each clusterByPronunciation(group) as cluster}
            {@const first = cluster.records[0]}
            {@const firstIndex = cluster.indexes[0]}
            {@const firstLanguage = interfaceLanguages.includes(first.Language) ? first.Language : "en"}
            <div class="record">
              {@render pronunciation(first, firstIndex, firstLanguage)}
              <p class="hint">
                {t("previousResult", { query: previousQuery })}
              </p>
              {#each cluster.records as entry}
              {#each compactMeanings(entry.Meanings) as meaning}<section>
                  {#if meaning.PartOfSpeech?.trim()}<h3>
                      {meaning.PartOfSpeech}
                    </h3>{/if}
                  <ol>
                    {#each meaning.Definitions as definition}<li>
                        {definition}
                      </li>{/each}
                  </ol>
                </section>{/each}
              {/each}
              <p class="source">
                {t("source")}: {first.Source.Name}
                {first.Source.Attribution || ""}{#if safeLink(first.Source.URL)}
                  · <a
                    href={safeLink(first.Source.URL)}
                    target="_blank"
                    rel="noreferrer">{t("source")}</a
                  >{/if}{#if safeLink(first.Source.LicenseURL)}
                  · <a
                    href={safeLink(first.Source.LicenseURL)}
                    target="_blank"
                    rel="noreferrer">{t("license")}</a
                  >{/if}
              </p>
              {#if !safeLink(first.Source?.URL) || !safeLink(first.Source?.LicenseURL)}
                <p class="hint">{t("missingAttribution")}</p>
              {/if}
            </div>{/each}
        </article>{/each}
    {:else if !entries.length && !busy}
      <div class="notice">
        <strong>{t("offlineHeading")}</strong>
        <p>{t("offlineIntro")}</p>
        <button
          class="link"
          onclick={() => {
            page = "dictionaries";
            refresh();
          }}>{t("viewDictionaries")}</button
        >
      </div>
    {/if}
  {:else}<h1>{t("offlineDictionaries")}</h1>
    <p>{t("dictionariesIntro")}</p>
    {#if metadataError}<p class="error" role="alert">{t(metadataError)}</p>
      <button onclick={refresh}>{t("retryMetadata")}</button>{/if}
    {#if dictionaries.length}{#each dictionaries as dictionary}<article>
          <div class="title">
            <h2>{dictionary.Name}</h2>
            <span class="badge"
              >{dictionary.Installed
                ? t("installed")
                : progress?.DictionaryID === dictionary.ID &&
                    progress?.State === "installing"
                  ? t("installing")
                  : progress?.DictionaryID === dictionary.ID &&
                      progress?.State === "downloading"
                    ? t("downloading")
                    : t("notInstalled")}</span
            >
          </div>
          <p class="hint">
            {t("dictionaryLanguage", {
              language: t(languageKey(dictionary.Language)),
            })}<br />{t("source")}:
            <a
              href={dictionary.Source.AdditionalURLs[0]}
              target="_blank"
              rel="noreferrer">Wiktionary · xxyzz</a
            ><br />{t("license")}:
            <a
              href={dictionary.Source.LicenseURL}
              target="_blank"
              rel="noreferrer">{dictionary.License}</a
            >
            · {t("downloadLabel")}: {(
              dictionary.DownloadBytes / 1000000
            ).toFixed(0)} MB
          </p>
          {#if progress?.DictionaryID === dictionary.ID && progress?.State === "downloading"}<progress
              aria-label={t("dictionaryDownload")}
              max={progress.TotalBytes}
              value={progress.BytesRead}
            ></progress>
            <p class="hint">
              {t("progress", {
                read: (progress.BytesRead / 1000000).toFixed(1),
                total: (progress.TotalBytes / 1000000).toFixed(0),
              })}
            </p>{:else if progress?.DictionaryID === dictionary.ID && progress?.State === "installing"}<p
              class="notice"
            >
              {t("checking")}
            </p>{:else if error && errorID === dictionary.ID}<button
              onclick={() => download(dictionary)}>{t("tryAgain")}</button
            >{:else if dictionary.Installed}<p class="notice">
              {t("ready")}
            </p>{:else}<button onclick={() => download(dictionary)}
              >{t("downloadLabel")}</button
            >{/if}{#if error && errorID === dictionary.ID}<p
              class="error"
              role="alert"
            >
              {t(error)}
            </p>{/if}
        </article>{/each}
      <p class="hint">
        {t("continueLookup")}
      </p>{:else if !metadataError}<p role="status">
        {t("loadingMetadata")}
      </p>{/if}
    {#if voices.length}
      <article>
        <div class="title">
          <h2>{t("naturalVoices")}</h2>
          <span class="badge">{t("piperOptional")}</span>
        </div>
        {#each voices as pack}
          <div class="voice-pack">
            <div class="title">
              <h3>{pack.Name}</h3>
              <span class="badge">{t(voiceState(pack))}</span>
            </div>
            <p class="hint">
              {t("downloadLabel")}: {(pack.SizeBytes / 1000000).toFixed(0)} MB
            </p>
            {#if voiceProgress?.DictionaryID === pack.ID && voiceProgress?.State === "downloading"}<progress
                aria-label={t("voiceDownload")}
                max={voiceProgress.TotalBytes}
                value={voiceProgress.BytesRead}
              ></progress>
              <p class="hint">
                {t("progress", {
                  read: (voiceProgress.BytesRead / 1000000).toFixed(1),
                  total: (voiceProgress.TotalBytes / 1000000).toFixed(0),
                })}
              </p>{:else if voiceProgress?.DictionaryID === pack.ID && voiceProgress?.State === "installing"}<p
                class="notice"
              >
                {t("checking")}
              </p>{:else if voiceError && voiceErrorID === pack.ID}<button
                onclick={() => downloadVoice(pack)}>{t("tryAgain")}</button
              >{:else if !pack.Installed}<button
                disabled={!!pack.Blocked}
                onclick={() => downloadVoice(pack)}>{t("downloadLabel")}</button
              >{/if}
            {#if !pack.Installed && pack.Blocked}<p class="hint">
                {voiceBlockedKey(pack.Reason)
                  ? t(voiceBlockedKey(pack.Reason))
                  : pack.Blocked}
              </p>{/if}
            {#if voiceError && voiceErrorID === pack.ID}<p
                class="error"
                role="alert"
              >
                {t(voiceError)}
              </p>{/if}
          </div>
        {/each}
      </article>
    {/if}{/if}
</main></div>
{#snippet modeIcon(mode)}
  <svg viewBox="0 0 24 24" aria-hidden="true"
    >{#if mode === "system"}<rect x="3" y="4" width="18" height="13" rx="2" /><path
        d="M8 21h8M12 17v4"
      />{:else if mode === "light"}<circle cx="12" cy="12" r="4" /><path
        d="M12 2v2M12 20v2M4.93 4.93l1.42 1.42M17.65 17.65l1.42 1.42M2 12h2M20 12h2M4.93 19.07l1.42-1.42M17.65 6.35l1.42-1.42"
      />{:else}<path
        d="M20.5 14.2A8.5 8.5 0 0 1 9.8 3.5a8.5 8.5 0 1 0 10.7 10.7Z"
      />{/if}</svg
  >
{/snippet}
<svelte:window onclick={outsideClick} />
<footer>
  <div class="footer-inner">
    <div class="menu" data-menu="language">
      <button
        type="button"
        id="interface-language"
        class="menu-trigger"
        aria-label={`${t("language")}: ${languages.find((l) => l.value === interfaceLanguage)?.name}`}
        title={t("language")}
        aria-haspopup="menu"
        aria-expanded={openMenu === "language"}
        onclick={() => toggleMenu("language")}
        onkeydown={(event) => triggerKey(event, "language")}
        >{languages.find((l) => l.value === interfaceLanguage)?.name}</button
      >
      {#if openMenu === "language"}
        <div
          class="popup"
          role="menu"
          aria-label={t("language")}
          tabindex="-1"
          onkeydown={popupKey}
        >
          {#each languages as language}
            <button
              type="button"
              role="menuitemradio"
              class="menu-option"
              data-language={language.value}
              aria-checked={interfaceLanguage === language.value}
              tabindex="-1"
              onclick={() => chooseLanguage(language.value)}
              >{language.name}</button
            >
          {/each}
        </div>
      {/if}
    </div>
    <div class="menu" data-menu="appearance">
      <button
        type="button"
        class="menu-trigger icon-trigger"
        aria-label={`${t("appearance")}: ${t(appearance)}`}
        title={t("appearance")}
        aria-haspopup="menu"
        aria-expanded={openMenu === "appearance"}
        onclick={() => toggleMenu("appearance")}
        onkeydown={(event) => triggerKey(event, "appearance")}
        >{@render modeIcon(appearance)}</button
      >
      {#if openMenu === "appearance"}
        <div
          class="popup"
          role="menu"
          aria-label={t("appearance")}
          tabindex="-1"
          onkeydown={popupKey}
        >
          {#each appearanceModes as mode}
            <button
              type="button"
              role="menuitemradio"
              class="menu-option mode"
              data-mode={mode}
              aria-checked={appearance === mode}
              tabindex="-1"
              onclick={() => chooseAppearance(mode)}
              >{@render modeIcon(mode)}<span>{t(mode)}</span></button
            >
          {/each}
        </div>
      {/if}
    </div>
    {#if version}<span class="version"
        >{version === "dev" ? "dev" : `v${version}`}</span
      >{/if}
  </div>
</footer>

<style>
  :global(html) {
    --bg: #eef2ef;
    --text: #21352a;
    --muted: #50685a;
    --border: #cad7cd;
    --input-border: #aabdaf;
    --surface: white;
    --accent: #245d42;
    --button-text: white;
    --notice: #e3eee5;
    --badge: #edf3ee;
    --rule: #e5eee7;
    --error-bg: #fff1ea;
    --error-text: #713d27;
    --focus: #174633;
  }
  :global(html[data-theme="dark"]) {
    color-scheme: dark;
    --bg: #17221b;
    --text: #e4eee7;
    --muted: #b2c5b7;
    --border: #415548;
    --input-border: #607a69;
    --surface: #202f25;
    --accent: #a5d6b4;
    --button-text: #172a1e;
    --notice: #25372b;
    --badge: #344a3b;
    --rule: #415548;
    --error-bg: #4b3027;
    --error-text: #ffd6c2;
    --focus: #a5d6b4;
  }
  footer {
    flex: none;
    width: 100%;
    background: var(--bg);
    z-index: 2;
  }
  .footer-inner {
    max-width: 760px;
    margin: auto;
    padding: 14px 28px;
    border-top: 1px solid var(--border);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    color: var(--muted);
    font-size: 13px;
  }
  .version {
    margin-left: auto;
    font-size: 11px;
    opacity: 0.85;
  }
  .menu {
    position: relative;
  }
  .menu-trigger {
    font: inherit;
    font-weight: 400;
    min-height: 34px;
    padding: 4px 10px;
    border: 1px solid var(--input-border);
    border-radius: 7px;
    background: var(--surface);
    color: var(--text);
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  .menu-trigger.icon-trigger {
    width: 38px;
    padding: 0;
    justify-content: center;
  }
  .menu-trigger[aria-expanded="true"] {
    border-color: var(--accent);
  }
  .popup {
    position: absolute;
    bottom: calc(100% + 6px);
    left: 0;
    z-index: 20;
    min-width: 140px;
    max-width: calc(100vw - 36px);
    padding: 4px;
    display: flex;
    flex-direction: column;
    gap: 2px;
    border: 1px solid var(--border);
    border-radius: 9px;
    background: var(--surface);
    box-shadow: 0 4px 14px #0003;
  }
  .menu-option {
    font: inherit;
    font-weight: 400;
    min-height: 34px;
    padding: 4px 10px;
    display: flex;
    align-items: center;
    gap: 8px;
    border: 0;
    border-radius: 6px;
    background: transparent;
    color: var(--text);
    text-align: left;
    cursor: pointer;
  }
  .menu-option:hover {
    background: var(--bg);
  }
  .menu-option[aria-checked="true"] {
    background: var(--bg);
    font-weight: 600;
  }
  .menu-option[aria-checked="true"]::after {
    content: "✓";
    margin-left: auto;
    padding-left: 10px;
  }
  .menu svg {
    width: 19px;
    height: 19px;
    flex: none;
    fill: none;
    stroke: currentColor;
    stroke-width: 1.8;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
  :global(*) {
    box-sizing: border-box;
  }
  :global(html),
  :global(body) {
    height: 100%;
  }
  :global(body) {
    display: flex;
    flex-direction: column;
    margin: 0;
    background: var(--bg);
    color: var(--text);
    font:
      16px/1.55 system-ui,
      sans-serif;
  }
  main {
    width: 100%;
    max-width: 760px;
    margin: 0 auto;
    padding: 28px;
  }
  .scroll {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    /* Contain the absolutely positioned .sr-only elements, or they extend the
       page and the window gets a second scrollbar. */
    position: relative;
  }
  .pronunciation-missing {
    margin: 0 0 0.75rem;
  }
  .warning {
    position: relative;
    display: inline-block;
    margin-left: 0.4rem;
    vertical-align: middle;
  }
  .warning-icon {
    display: inline-flex;
    border-radius: 4px;
    cursor: help;
  }
  .warning-icon:focus-visible {
    outline: 2px solid var(--text);
    outline-offset: 2px;
  }
  .warning-icon svg {
    width: 1.1em;
    height: 1.1em;
    fill: none;
    stroke: var(--muted);
    stroke-width: 2;
    stroke-linejoin: round;
    stroke-linecap: round;
  }
  .warning-tip {
    position: absolute;
    left: 0;
    top: 100%;
    z-index: 2;
    width: max-content;
    max-width: min(18rem, calc(100vw - 5rem));
    padding: 6px 10px;
    border: 1px solid var(--border);
    border-radius: 6px;
    background: var(--bg);
    color: var(--text);
    font-size: 14px;
    display: none;
    pointer-events: none;
  }
  .warning:hover .warning-tip,
  .warning:focus-within .warning-tip,
  .warning-icon:focus-visible + .warning-tip {
    display: block;
  }
  header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    border-bottom: 1px solid var(--border);
    padding-bottom: 16px;
    margin-bottom: 30px;
  }
  header strong {
    font-size: 21px;
  }
  h1 {
    font-size: 27px;
    line-height: 1.2;
    margin: 0 0 8px;
  }
  h2 {
    font-size: 21px;
    margin: 0;
  }
  h3 {
    font-size: 15px;
    color: var(--muted);
    font-style: italic;
  }
  p {
    margin: 8px 0 16px;
  }
  form {
    margin-top: 26px;
  }
  label {
    display: block;
    font-weight: 650;
    margin-bottom: 6px;
  }
  .search {
    display: flex;
    gap: 8px;
  }
  input {
    flex: 1;
    min-width: 0;
    border: 1px solid var(--input-border);
    border-radius: 7px;
    padding: 11px 12px;
    font: inherit;
    background: var(--surface);
  }
  button {
    font: inherit;
    font-weight: 650;
    border: 1px solid var(--accent);
    border-radius: 7px;
    padding: 10px 15px;
    background: var(--accent);
    color: var(--button-text);
    cursor: pointer;
  }
  .link {
    border: 0;
    padding: 0;
    background: none;
    color: var(--accent);
    text-align: left;
  }
  a {
    color: var(--accent);
  }
  button:focus-visible,
  input:focus-visible,
  a:focus-visible {
    outline: 3px solid var(--focus);
    outline-offset: 3px;
  }
  .pronunciation {
    margin: 0 0 0.75rem;
    font-family:
      "Noto Sans", "DejaVu Sans", "Segoe UI", "Arial Unicode MS", system-ui,
      sans-serif;
    overflow-wrap: anywhere;
  }
  button.play-button {
    display: inline-grid;
    place-items: center;
    width: 22px;
    height: 22px;
    padding: 0;
    margin-left: 4px;
    border-radius: 50%;
    background: var(--surface);
    color: var(--accent);
    vertical-align: middle;
  }
  button.play-button svg {
    width: 12px;
    height: 12px;
    fill: currentColor;
  }
  button.play-button.playing {
    background: var(--accent);
    color: var(--button-text);
  }
  .playback-message {
    font-family: system-ui, sans-serif;
    font-size: 13px;
    color: var(--error-text);
  }
  .hint,
  .source {
    font-size: 13px;
    color: var(--muted);
  }
  .notice {
    background: var(--notice);
    border-radius: 8px;
    padding: 14px;
    margin-top: 18px;
  }
  .notice p {
    margin: 5px 0;
  }
  .alternative-group {
    margin-top: 12px;
    padding: 10px 12px;
    border-radius: 8px;
    background: var(--notice);
  }
  .alternative-buttons {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-top: 6px;
  }
  button.alternative-button {
    background: var(--surface);
    color: var(--accent);
    padding: 6px 10px;
    overflow-wrap: anywhere;
  }
  article {
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: 10px;
    margin-top: 20px;
    padding: 20px;
  }
  .record + .record {
    border-top: 1px solid var(--rule);
    margin-top: 16px;
    padding-top: 16px;
  }
  .title {
    display: flex;
    align-items: start;
    justify-content: space-between;
    gap: 10px;
  }
  .voice-pack {
    border-top: 1px solid var(--rule);
    margin-top: 14px;
    padding-top: 14px;
  }
  .voice-pack p {
    margin-bottom: 10px;
  }
  .badge {
    font-size: 12px;
    background: var(--badge);
    border-radius: 20px;
    padding: 4px 9px;
    white-space: nowrap;
  }
  .source {
    border-top: 1px solid var(--rule);
    padding-top: 12px;
    margin-bottom: 0;
  }
  section h3,
  section li {
    overflow-wrap: anywhere;
  }
  li {
    white-space: pre-wrap;
    margin-bottom: 8px;
  }
  .error {
    background: var(--error-bg);
    color: var(--error-text);
    padding: 12px;
    border-radius: 8px;
  }
  progress {
    width: 100%;
    accent-color: #307a53;
  }
  @media (max-width: 460px) {
    main {
      padding: 18px;
    }
    .footer-inner {
      padding: 10px 18px;
      gap: 8px;
    }
    .search {
      flex-wrap: wrap;
    }
    .search input {
      min-width: 180px;
    }
  }
</style>
