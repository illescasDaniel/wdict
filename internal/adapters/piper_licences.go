package adapters

import _ "embed"

// The eSpeak NG licence text and bundling notice that accompany the Piper
// runtime (piper-tts bundles eSpeak NG, GPLv3). installRuntime writes both
// into <runtime dir>/licenses.
var (
	//go:embed piperlicenses/espeak-ng-COPYING
	espeakCopying []byte
	//go:embed piperlicenses/espeak-ng-BUNDLING.txt
	espeakBundling []byte
)

const (
	piperLicensesDir   = "licenses"
	espeakCopyingName  = "espeak-ng-COPYING"
	espeakBundlingName = "espeak-ng-BUNDLING.txt"
)
