import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import Page from './+page.svelte';
import { chooseLanguage } from './menu-helpers.js';
import { resources } from '../language.js';
import { call, onLookupResult, onLookupAlternatives } from '../lib-api.js';

vi.mock('../lib-api.js', () => ({
	call: vi.fn(),
	onLookupResult: vi.fn(),
	onLookupAlternatives: vi.fn()
}));

const source = {
	Name: 'Wiktionary', Attribution: 'Contributors',
	URL: 'https://example.com/entry', LicenseURL: 'https://example.com/license'
};
const entry = (headword, definition, extra = {}) => ({
	Headword: headword, Language: 'de',
	Meanings: [{ PartOfSpeech: 'Substantiv', Definitions: [definition] }],
	Source: source, ...extra
});
const outcome = (language, result, { query = 'Haus', id = 'search-1', attempt } = {}) => ({
	SearchID: id, Query: query, Language: language, Result: result, ...(attempt ? { Attempt: attempt } : {})
});
const found = (value, origin = 'online') => ({ Status: 'found', Origin: origin, Entries: [value] });
const suggestions = (values = {}) => ({
	SearchID: 'search-1', Query: 'Haus', Language: 'de', Attempt: 1,
	Status: 'ready', BaseForms: [], Spelling: [], ...values
});
const before = (a, b) => Boolean(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);
const germanGroup = () => screen.getByRole('heading', { name: 'Deutsch' }).closest('article');

let deliverLookup;
let deliverAlternatives;
let searchNumber;

beforeEach(() => {
	localStorage.clear();
	searchNumber = 0;
	deliverLookup = undefined;
	deliverAlternatives = undefined;
	call.mockReset();
	onLookupResult.mockImplementation(async (handler) => { deliverLookup = handler; return () => {}; });
	onLookupAlternatives.mockImplementation(async (handler) => { deliverAlternatives = handler; return () => {}; });
	call.mockImplementation(async (method) => {
		if (method === 'Lookup') return `search-${++searchNumber}`;
		if (method === 'Dictionaries' || method === 'ListVoices') return [];
		return {};
	});
});
afterEach(() => {
	cleanup();
	localStorage.clear();
	document.documentElement.lang = 'en';
});

async function startSearch(word) {
	render(Page);
	await waitFor(() => expect(deliverAlternatives).toBeTypeOf('function'));
	await fireEvent.input(screen.getByLabelText('Word or phrase'), { target: { value: word } });
	await fireEvent.click(screen.getByRole('button', { name: 'Look up' }));
	await waitFor(() => expect(call).toHaveBeenCalledWith('Lookup', word));
}
async function submit(word) {
	await fireEvent.input(screen.getByLabelText('Wort oder Ausdruck'), { target: { value: word } });
	await fireEvent.click(screen.getByRole('button', { name: 'Nachschlagen' }));
	await waitFor(() => expect(call).toHaveBeenCalledWith('Lookup', word));
}
async function searchInGerman(word) {
	render(Page);
	await waitFor(() => expect(deliverAlternatives).toBeTypeOf('function'));
	await chooseLanguage('de');
	await waitFor(() => expect(document.documentElement.lang).toBe('de'));
	await submit(word);
}

describe('German support', () => {
	it('given_german_interface_when_search_completes_then_german_group_is_first_and_footer_shows_deutsch', async () => {
		// given
		await startSearch('Haus');
		await chooseLanguage('de');
		await waitFor(() => expect(document.documentElement.lang).toBe('de'));
		// when
		deliverLookup(outcome('en', found(entry('house', 'English definition', { Language: 'en' }))));
		deliverLookup(outcome('es', found(entry('casa', 'definición española', { Language: 'es' }))));
		deliverLookup(outcome('fr', found(entry('maison', 'définition française', { Language: 'fr' }))));
		deliverLookup(outcome('de', found(entry('Haus', 'Gebäude zum Wohnen'))));
		await screen.findByText('Gebäude zum Wohnen');
		// then
		expect(screen.getByRole('button', { name: /^Sprache: Deutsch/ })).toBeTruthy();
		const german = screen.getByText('Gebäude zum Wohnen');
		const english = screen.getByText('English definition');
		const spanish = screen.getByText('definición española');
		const french = screen.getByText('définition française');
		expect(before(german, english)).toBe(true);
		expect(before(english, spanish)).toBe(true);
		expect(before(spanish, french)).toBe(true);
		expect(screen.getByRole('heading', { name: /^Deutsch · Haus$/ })).toBeTruthy();
		expect(screen.getByRole('heading', { name: /^Englisch · house$/ })).toBeTruthy();
	});

	it('given_saved_german_preference_when_app_starts_then_german_is_used', async () => {
		// given
		localStorage.setItem('wdict-language', 'de');
		// when
		render(Page);
		// then
		await waitFor(() => expect(document.documentElement.lang).toBe('de'));
		expect(screen.getByRole('button', { name: /^Sprache: Deutsch/ })).toBeTruthy();
		expect(screen.getByLabelText('Wort oder Ausdruck')).toBeTruthy();
		expect(resources.de.translation).toBeTruthy();
		expect(Object.keys(resources.de.translation).sort()).toEqual(Object.keys(resources.en.translation).sort());
		for (const key of Object.keys(resources.en.translation)) {
			const params = (message) => [...message.matchAll(/{{\s*([^{}]+?)\s*}}/g)].map((m) => m[1]).sort();
			expect(resources.de.translation[key]).toBeTruthy();
			expect(params(resources.de.translation[key])).toEqual(params(resources.en.translation[key]));
		}
	});

	it.each(['it', 'DE', 'de-DE'])('given_unsupported_saved_preference_%s_when_app_starts_then_english_is_used', async (saved) => {
		// given
		localStorage.setItem('wdict-language', saved);
		// when
		render(Page);
		// then
		await waitFor(() => expect(screen.getByRole('button', { name: /^Language: English/ })).toBeTruthy());
		expect(document.documentElement.lang).toBe('en');
	});

	it('given_german_result_from_old_search_when_new_search_starts_then_old_result_cannot_replace_current', async () => {
		// given
		await startSearch('alt');
		await chooseLanguage('de');
		await submit('neu');
		deliverLookup(outcome('de', found(entry('neu', 'neue Definition')), { query: 'neu', id: 'search-2' }));
		await screen.findByText('neue Definition');
		// when
		deliverLookup(outcome('de', found(entry('alt', 'alte Definition')), { query: 'alt', id: 'search-1' }));
		// then
		expect(screen.getByText('neue Definition')).toBeTruthy();
		expect(screen.queryByText('alte Definition')).toBeNull();
	});

	it('given_german_no_entry_when_search_runs_then_kein_eintrag_is_shown_without_unavailable_message_or_retry', async () => {
		// given
		await searchInGerman('Hauses');
		deliverLookup(outcome('en', found(entry('house', 'English definition', { Language: 'en' })), { query: 'Hauses' }));
		deliverLookup(outcome('es', found(entry('casa', 'definición española', { Language: 'es' })), { query: 'Hauses' }));
		deliverLookup(outcome('fr', found(entry('maison', 'définition française', { Language: 'fr' })), { query: 'Hauses' }));
		// when
		deliverLookup(outcome('de', { Status: 'not_found' }, { query: 'Hauses' }));
		// then
		const group = within(await waitFor(germanGroup));
		expect(group.getByText('Kein Eintrag gefunden.')).toBeTruthy();
		expect(group.getByRole('status').textContent).toBe('Suche nach möglichen Alternativen…');
		deliverAlternatives(suggestions({ Query: 'Hauses', BaseForms: [] }));
		expect(await group.findByText('Keine Vorschläge gefunden.')).toBeTruthy();
		expect(screen.queryByText('Online-Suche auf Deutsch nicht verfügbar.', { exact: false })).toBeNull();
		expect(screen.queryByRole('button', { name: /Erneut auf Deutsch/ })).toBeNull();
		expect(screen.queryByText('Vorschläge sind derzeit nicht verfügbar.')).toBeNull();
	});

	it('given_german_online_unavailable_when_search_runs_then_german_retry_shows_and_other_results_stay', async () => {
		// given
		await searchInGerman('Haus');
		deliverLookup(outcome('en', found(entry('house', 'English result', { Language: 'en' }))));
		deliverLookup(outcome('es', found(entry('casa', 'Resultado español', { Language: 'es' }))));
		deliverLookup(outcome('fr', found(entry('maison', 'Résultat français', { Language: 'fr' }))));
		// when
		deliverLookup(outcome('de', { Status: 'source_unavailable' }));
		// then
		expect(await screen.findByText(/Online-Suche auf Deutsch nicht verfügbar\./)).toBeTruthy();
		expect(screen.getByText('English result')).toBeTruthy();
		const retry = screen.getByRole('button', { name: 'Erneut auf Deutsch versuchen' });
		await userEvent.click(retry);
		expect(call).toHaveBeenCalledWith('RetryLanguage', 'search-1', 'Haus', 'de');
		expect(screen.getByText('English result')).toBeTruthy();
		expect(call.mock.calls.filter(([method]) => method === 'Lookup')).toHaveLength(1);
	});

	it('given_german_suggestions_unavailable_when_miss_shown_then_message_retry_and_no_partial_list', async () => {
		// given
		await searchInGerman('Hauses');
		deliverLookup(outcome('en', found(entry('house', 'English result', { Language: 'en' })), { query: 'Hauses' }));
		deliverLookup(outcome('es', { Status: 'not_found' }, { query: 'Hauses' }));
		deliverLookup(outcome('fr', { Status: 'not_found' }, { query: 'Hauses' }));
		deliverLookup(outcome('de', { Status: 'not_found' }, { query: 'Hauses' }));
		await waitFor(germanGroup);
		// when
		deliverAlternatives(suggestions({ Query: 'Hauses', Status: 'unavailable' }));
		// then
		const group = within(germanGroup());
		expect(await group.findByText('Vorschläge sind derzeit nicht verfügbar.')).toBeTruthy();
		expect(group.getByText('Kein Eintrag gefunden.')).toBeTruthy();
		expect(group.queryByText('Mögliche Alternativen')).toBeNull();
		await userEvent.click(group.getByRole('button', { name: 'Erneut auf Deutsch versuchen' }));
		expect(call).toHaveBeenCalledWith('RetryLanguage', 'search-1', 'Hauses', 'de');
	});

	it('given_german_suggestions_timed_out_when_miss_shown_then_timeout_message_and_retry_show', async () => {
		// given
		await searchInGerman('Hauses');
		deliverLookup(outcome('en', found(entry('house', 'English result', { Language: 'en' })), { query: 'Hauses' }));
		deliverLookup(outcome('es', { Status: 'not_found' }, { query: 'Hauses' }));
		deliverLookup(outcome('fr', { Status: 'not_found' }, { query: 'Hauses' }));
		deliverLookup(outcome('de', { Status: 'not_found' }, { query: 'Hauses' }));
		await waitFor(germanGroup);
		// when
		deliverAlternatives(suggestions({ Query: 'Hauses', Status: 'timed_out' }));
		// then
		const group = within(germanGroup());
		expect(await group.findByText('Die Vorschläge haben die Zeitgrenze überschritten.')).toBeTruthy();
		expect(group.getByText('Kein Eintrag gefunden.')).toBeTruthy();
		expect(group.queryByText('Mögliche Alternativen')).toBeNull();
		expect(group.getByRole('button', { name: 'Erneut auf Deutsch versuchen' })).toBeTruthy();
	});

	it.each([
		['english', 'unavailable', 'en', 'English', 'house', 'Suggestions are unavailable right now.', 'Retry English'],
		['english', 'timed_out', 'en', 'English', 'house', 'Suggestions timed out.', 'Retry English'],
		['spanish', 'unavailable', 'es', 'Spanish', 'casa', 'Suggestions are unavailable right now.', 'Retry Spanish'],
		['spanish', 'timed_out', 'es', 'Spanish', 'casa', 'Suggestions timed out.', 'Retry Spanish'],
		['french', 'unavailable', 'fr', 'French', 'maison', 'Suggestions are unavailable right now.', 'Retry French'],
		['french', 'timed_out', 'fr', 'French', 'maison', 'Suggestions timed out.', 'Retry French']
	])('given_%s_suggestions_%s_when_miss_shown_then_retry_is_offered', async (_name, status, language, heading, word, message, retryName) => {
		// given
		await startSearch(word);
		for (const other of ['en', 'es', 'fr', 'de']) {
			deliverLookup(outcome(other, { Status: 'not_found' }, { query: word }));
		}
		const group = within(await waitFor(() => screen.getByRole('heading', { name: heading }).closest('article')));
		// when
		deliverAlternatives(suggestions({ Query: word, Language: language, Status: status }));
		// then
		expect(await group.findByText(message)).toBeTruthy();
		await userEvent.click(group.getByRole('button', { name: retryName }));
		expect(call).toHaveBeenCalledWith('RetryLanguage', 'search-1', word, language);
	});

	it('given_german_entry_with_markup_or_javascript_links_when_shown_then_markup_is_text_and_links_are_inactive', async () => {
		// given
		await searchInGerman('Haus');
		const hostile = entry('Haus', '<img src=x onerror="alert(1)"><script>alert(2)</script>Gebäude', {
			Source: { Name: 'Wiktionary', URL: 'javascript:alert(3)', LicenseURL: 'javascript:alert(4)' }
		});
		// when
		deliverLookup(outcome('de', found(hostile)));
		deliverLookup(outcome('en', { Status: 'not_found' }));
		deliverLookup(outcome('es', { Status: 'not_found' }));
		deliverLookup(outcome('fr', { Status: 'not_found' }));
		// then
		expect(await screen.findByText('<img src=x onerror="alert(1)"><script>alert(2)</script>Gebäude')).toBeTruthy();
		expect(document.querySelector('img')).toBeNull();
		expect(document.querySelector('script')).toBeNull();
		expect(document.querySelectorAll('a[href^="javascript:"]')).toHaveLength(0);
	});

	it('given_german_text_missing_when_screen_shows_it_then_english_string_is_used_and_no_key_name_shows', async () => {
		// given
		const german = resources.de.translation;
		const saved = german.privacy;
		delete german.privacy;
		try {
			render(Page);
			// when
			await chooseLanguage('de');
			await waitFor(() => expect(document.documentElement.lang).toBe('de'));
			// then
			expect(screen.getByText(resources.en.translation.privacy)).toBeTruthy();
			expect(screen.queryByText('privacy')).toBeNull();
		} finally {
			german.privacy = saved;
		}
	});

	it('given_previous_german_result_when_pronunciation_is_played_then_german_language_is_sent', async () => {
		// given
		await searchInGerman('Haus');
		deliverLookup(outcome('de', found(entry('Haus', 'Gebäude', {
			Pronunciations: [{ Text: '/haʊ̯s/', Label: '🇩🇪', LabelTitle: 'German' }]
		}))));
		deliverLookup(outcome('en', { Status: 'not_found' }));
		deliverLookup(outcome('es', { Status: 'not_found' }));
		deliverLookup(outcome('fr', { Status: 'not_found' }));
		await screen.findByText('Gebäude');
		// when
		await submit('Hauss');
		for (const language of ['en', 'es', 'fr', 'de']) {
			deliverLookup(outcome(language, { Status: 'source_unavailable' }, { query: 'Hauss', id: 'search-2' }));
		}
		await screen.findAllByText(/Vorheriges Ergebnis/);
		await userEvent.click(screen.getByRole('button', { name: /Aussprache abspielen — German/ }));
		// then
		await waitFor(() => expect(call).toHaveBeenCalledWith('PlayPronunciation', expect.objectContaining({
			Language: 'de', Headword: 'Haus', Text: '/haʊ̯s/'
		})));
	});

	it('given_german_install_fails_when_user_starts_then_error_retry_shows_and_dictionary_not_installed', async () => {
		// given
		const dictionary = {
			ID: 'de-wiktionary', Name: 'Deutsches Wörterbuch', DownloadBytes: 1000000, Installed: false,
			License: 'CC BY-SA',
			Source: { AdditionalURLs: ['https://example.com'], LicenseURL: 'https://example.com/license' }
		};
		call.mockImplementation(async (method) => {
			if (method === 'Lookup') return `search-${++searchNumber}`;
			if (method === 'Dictionaries') return [dictionary];
			if (method === 'Download') throw Error('network');
			return {};
		});
		const germanRow = () => screen.getByRole('heading', { name: 'Deutsches Wörterbuch' }).closest('article');
		render(Page);
		await waitFor(() => expect(deliverAlternatives).toBeTypeOf('function'));
		await chooseLanguage('de');
		await waitFor(() => expect(document.documentElement.lang).toBe('de'));
		await userEvent.click(screen.getByRole('button', { name: 'Offline-Inhalte' }));
		await screen.findByRole('heading', { name: 'Deutsches Wörterbuch' });
		// when
		await userEvent.click(within(germanRow()).getByRole('button', { name: 'Herunterladen' }));
		// then
		expect(await screen.findByText('Das Wörterbuch konnte nicht installiert werden. Prüfen Sie Ihre Verbindung und den verfügbaren Speicherplatz und versuchen Sie es erneut.')).toBeTruthy();
		expect(call).toHaveBeenCalledWith('Download', 'de-wiktionary');
		expect(within(germanRow()).getByRole('button', { name: 'Erneut versuchen' })).toBeTruthy();
		expect(within(germanRow()).getByText('Nicht installiert')).toBeTruthy();
	});
});
