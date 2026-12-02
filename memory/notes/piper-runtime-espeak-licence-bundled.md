---
name: piper-runtime-espeak-licence-bundled
description: The Piper runtime install writes the eSpeak NG licence text and a notice into its licenses folder, because piper-tts contains eSpeak NG as an in-process library
type: decision
date: 2026-12-02
status: current
supersedes:
superseded_by:
source:
---
The R9 licence check found that piper-tts ships eSpeak NG as an in-process library (GPLv3) in the venv, while the AppImage bundles only the unmodified eSpeak NG command-line program. The user asked for the licence text to be bundled, and the install now writes espeak-ng-COPYING and a short notice into the runtime's licenses folder, also when the download screen lists packs. The text is embedded in the app and a test checks it against packaging/linux/espeak-ng-COPYING. This does not change the AppImage rule that eSpeak NG runs as a separate process.
