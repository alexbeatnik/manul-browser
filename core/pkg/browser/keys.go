package browser

import (
	"strings"
	"unicode/utf8"
)

// keyNames is every name a key can be pressed by, longer than the character
// it types: the names of KeyboardEvent.key that Chromium passes on to the
// page, each of them tried. Any other name reaches the page as a keydown with
// an empty key, and the browser reports no error. Firefox presses fewer —
// those bidi.KeyValue maps — and refuses the rest itself.
//
// The map is from the name in lower case to the name.
var keyNames = func() map[string]string {
	names := map[string]string{}
	for _, name := range strings.Fields(`
		Alt AltGraph CapsLock Control Fn FnLock Hyper Meta NumLock ScrollLock Shift Super Symbol SymbolLock
		Enter Tab ArrowDown ArrowLeft ArrowRight ArrowUp End Home PageDown PageUp
		Backspace Clear Copy CrSel Cut Delete EraseEof ExSel Insert Paste Redo Undo
		Accept Again Attn Cancel ContextMenu Escape Execute Find Help Pause Play Props Select ZoomIn ZoomOut
		BrightnessDown BrightnessUp Eject LogOff Power PowerOff PrintScreen Hibernate Standby WakeUp
		AllCandidates Alphanumeric CodeInput Compose Convert Dead FinalMode GroupFirst GroupLast GroupNext
		GroupPrevious ModeChange NextCandidate NonConvert PreviousCandidate Process SingleCandidate
		HangulMode HanjaMode JunjaMode Eisu Hankaku Hiragana HiraganaKatakana KanaMode KanjiMode Katakana
		Romaji Zenkaku ZenkakuHankaku
		F1 F2 F3 F4 F5 F6 F7 F8 F9 F10 F11 F12 F13 F14 F15 F16 F17 F18 F19 F20 F21 F22 F23 F24
		Soft1 Soft2 Soft3 Soft4 Soft5 Soft6 Soft7 Soft8
		ChannelDown ChannelUp Close MailForward MailReply MailSend MediaClose MediaFastForward MediaPause
		MediaPlay MediaPlayPause MediaRecord MediaRewind MediaStop MediaTrackNext MediaTrackPrevious
		New Open Print Save SpellCheck Key11 Key12
		AudioBalanceLeft AudioBalanceRight AudioBassBoostDown AudioBassBoostToggle AudioBassBoostUp
		AudioFaderFront AudioFaderRear AudioSurroundModeNext AudioTrebleDown AudioTrebleUp
		AudioVolumeDown AudioVolumeUp AudioVolumeMute
		MicrophoneToggle MicrophoneVolumeDown MicrophoneVolumeUp MicrophoneVolumeMute
		SpeechCorrectionList SpeechInputToggle
		LaunchApplication1 LaunchApplication2 LaunchCalendar LaunchContacts LaunchMail LaunchMediaPlayer
		LaunchMusicPlayer LaunchPhone LaunchScreenSaver LaunchSpreadsheet LaunchWebBrowser LaunchWebCam
		LaunchWordProcessor LaunchAssistant LaunchControlPanel
		BrowserBack BrowserFavorites BrowserForward BrowserHome BrowserRefresh BrowserSearch BrowserStop
		AppSwitch Call Camera CameraFocus EndCall GoBack GoHome HeadsetHook LastNumberRedial Notification
		MannerMode VoiceDial
		TV TV3DMode TVAntennaCable TVAudioDescription TVAudioDescriptionMixDown TVAudioDescriptionMixUp
		TVContentsMenu TVDataService TVInput TVInputComponent1 TVInputComponent2 TVInputComposite1
		TVInputComposite2 TVInputHDMI1 TVInputHDMI2 TVInputHDMI3 TVInputHDMI4 TVInputVGA1 TVMediaContext
		TVNetwork TVNumberEntry TVPower TVRadioService TVSatellite TVSatelliteBS TVSatelliteCS
		TVSatelliteToggle TVTerrestrialAnalog TVTerrestrialDigital TVTimer
		AVRInput AVRPower ColorF0Red ColorF1Green ColorF2Yellow ColorF3Blue ColorF4Grey ColorF5Brown
		ClosedCaptionToggle Dimmer DisplaySwap DVR Exit
		FavoriteClear0 FavoriteClear1 FavoriteClear2 FavoriteClear3
		FavoriteRecall0 FavoriteRecall1 FavoriteRecall2 FavoriteRecall3
		FavoriteStore0 FavoriteStore1 FavoriteStore2 FavoriteStore3
		Guide GuideNextDay GuidePreviousDay Info InstantReplay Link ListProgram LiveContent Lock
		MediaApps MediaAudioTrack MediaLast MediaSkipBackward MediaSkipForward MediaStepBackward
		MediaStepForward MediaTopMenu NavigateIn NavigateNext NavigateOut NavigatePrevious
		NextFavoriteChannel NextUserProfile OnDemand Pairing PinPDown PinPMove PinPToggle PinPUp
		PlaySpeedDown PlaySpeedReset PlaySpeedUp RandomToggle RcLowBattery RecordSpeedNext RfBypass
		ScanChannelsToggle ScreenModeNext Settings SplitScreenToggle STBInput STBPower Subtitle Teletext
		VideoModeNext Wink ZoomToggle`) {
		names[strings.ToLower(name)] = name
	}
	return names
}()

// KnownKey reports whether key, spelled in any way PRESS takes, is a key: one
// character, or a name in keyNames.
func KnownKey(key string) bool {
	key = normalizeKeyName(key)
	return utf8.RuneCountInString(key) == 1 || keyNames[strings.ToLower(key)] != ""
}

// samsungKeys are the buttons of a Samsung TV's remote, by the names and
// codes of Samsung's "Remote Control" guide, table 3; the names are in lower
// case. The arrows, Enter and the digits are left out: their codes are a
// keyboard's. An app for the TV tells its buttons apart by keyCode, and no
// keyboard sends these.
var samsungKeys = map[string]int{
	"back": 10009, "exit": 10182, "menu": 18, "tools": 10135, "info": 457, "source": 10072,
	"guide": 458, "search": 10225, "extra": 10253, "caption": 10221, "e-manual": 10146,
	"3d": 10199, "picturesize": 10140, "soccer": 10228, "teletext": 10200, "mts": 10195,
	"minus":          189,
	"mediaplaypause": 10252, "mediaplay": 415, "mediapause": 19, "mediastop": 413,
	"mediarewind": 412, "mediafastforward": 417, "mediarecord": 416,
	"mediatrackprevious": 10232, "mediatracknext": 10233,
	"colorf0red": 403, "colorf1green": 404, "colorf2yellow": 405, "colorf3blue": 406,
	"channelup": 427, "channeldown": 428, "channellist": 10073, "previouschannel": 10190,
	"volumeup": 447, "volumedown": 448, "volumemute": 449,
}

// SamsungKeyCode is the keyCode a Samsung TV sends for a button of its
// remote, named as Samsung names it in any case, and whether there is such a
// button.
func SamsungKeyCode(key string) (int, bool) {
	code, ok := samsungKeys[strings.ToLower(strings.TrimSpace(key))]
	return code, ok
}
