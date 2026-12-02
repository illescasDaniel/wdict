---
name: spelling-words-use-piper
description: Words and phrases without an IPA transcription are spoken by Piper from their spelling with a warning icon, reversing the earlier eSpeak-only spelling path
type: decision
date: 2026-12-02
status: current
supersedes:
superseded_by:
source:
---
The user asked for the natural Piper voice on words with no transcription, instead of the robotic eSpeak fallback that said "Pronunciation unavailable in this source". The user chose a warning icon whose hover or focus text says the pronunciation is unavailable and is synthesised from spelling, and accepted trying all words and phrases with that warning. This reverses the earlier rule that English spelling playback bypassed Piper. The decision, its failure handling and the verification limits are in `sdd/piper-spelling-voice.html` (SDD-014). The grade was NEEDS WORK; the open items are the final failure wording for punctuation-only words and the manual visual checks.
