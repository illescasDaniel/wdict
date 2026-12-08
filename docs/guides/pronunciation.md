---
id: DOC-024
title: Pronunciation and voices
summary: eSpeak NG and Piper setup, playback fallbacks, requirements and third-party voice licenses
type: how-to
status: current
updated: 2026-12-08
verified:
covers: [internal/adapters/german.go, internal/adapters/audio_player.go, internal/adapters/piper.go, internal/adapters/piper_install.go, internal/adapters/piper_licences.go, internal/adapters/voices_catalog.go, internal/adapters/espeak.go, internal/core/playback_service.go, internal/core/ports.go, internal/core/wav.go, frontend/src/routes/+page.svelte, frontend/src/language.js, scripts/build-appimage.sh]
related: []
supersedes:
superseded_by:
---

# Pronunciation and voices

Pronunciation playback can optionally use natural neural voices ([Piper](https://github.com/OHF-Voice/piper1-gpl)): when a voice pack is installed, play buttons read the shown IPA transcription with a natural voice instead of eSpeak-NG. Words and phrases with no transcription are also spoken with the natural voice from their spelling, and the play button shows a warning icon that says the pronunciation may not be correct. Without a voice pack, playback is unchanged and eSpeak-NG remains the automatic fallback in both cases.

Synthesised audio is played natively using host players found on `PATH`. On macOS, the app tries the built-in `afplay` first. The other candidates are `pw-play`, `paplay`, `aplay` and `ffplay`, in that order. PipeWire and PulseAudio normally provide `pw-play` and `paplay`, respectively. Without a native player, playback falls back to the webview's audio element. The AppImage ships without the GStreamer plugins that WebKit needs for audio playback.

In the app's download screen, first install the **Piper runtime** once (≈ 210 MB installed; it runs in its own Python environment inside the app data directory and installs the pinned Piper version using pip; its dependencies are recorded in a manifest), then one voice per language (≈ 63–77 MB each, checksummed at the pinned Hugging Face revision). This requires `python3` (≥ 3.9) on the PATH; on Debian/Ubuntu also install `python3-venv`, or the runtime install cannot complete. Piper is third-party GPLv3 code ([COPYING](https://github.com/OHF-Voice/piper1-gpl/blob/main/COPYING)), attributed to **rhasspy / OHF-Voice piper voices**; each voice's dataset and licence are linked from its model card in the app ([en_GB-alba-medium](https://huggingface.co/rhasspy/piper-voices/blob/6b9cfaacb4fb2e02a9621227e3c1a48bec9710c3/en/en_GB/alba/medium/MODEL_CARD), [en_US-amy-medium](https://huggingface.co/rhasspy/piper-voices/blob/6b9cfaacb4fb2e02a9621227e3c1a48bec9710c3/en/en_US/amy/medium/MODEL_CARD), [es_ES-sharvard-medium](https://huggingface.co/rhasspy/piper-voices/blob/6b9cfaacb4fb2e02a9621227e3c1a48bec9710c3/es/es_ES/sharvard/medium/MODEL_CARD), [fr_FR-siwis-medium](https://huggingface.co/rhasspy/piper-voices/blob/0ca208afc2a2ee102b1e961e72e0a7e4907be3d0/fr/fr_FR/siwis/medium/MODEL_CARD)).

The German voice is [de_DE-thorsten-medium](https://huggingface.co/rhasspy/piper-voices/blob/0e65c26a78e9a841beb05f417d0240aca74d38cb/de/de_DE/thorsten/medium/MODEL_CARD), from the Thorsten-Voice dataset (CC0; credit Thorsten Müller). German words are spoken with the Piper voice from the IPA transcription, normalised for the voice's phonemes; without a voice pack, German uses the eSpeak NG fallback, which converts German IPA to eSpeak phonemes with its own German table.

The French SIWIS voice uses the [SIWIS French speech synthesis database](https://datashare.ed.ac.uk/handle/10283/2353) and a model fine-tuned from a [Hi-Fi TTS](https://www.openslr.org/109/) base; both datasets identify CC BY 4.0. Credit the dataset contributors and the voice publisher. The eSpeak French fallback may merge some distinctions: with eSpeak NG 1.52, *brin* and *brun* produced identical audio in a local check.

The Piper runtime also contains eSpeak NG as an in-process library, with its voice data. eSpeak NG is GPLv3 ([upstream](https://github.com/espeak-ng/espeak-ng)). The app does not ship that library in the AppImage, which carries only the unmodified eSpeak NG command-line program. The runtime is installed from PyPI into the app's own Python environment. The install writes the eSpeak NG licence text (espeak-ng-COPYING) and a short notice into the runtime's licenses folder.
