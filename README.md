# LiveBuddy for Windows

Windows-only implementation of LiveBuddy using Go, Wails v3, Vue 3 and WASAPI.

## Implemented

- WASAPI loopback capture for Windows system audio.
- Default microphone capture and system-audio/microphone mixing.
- Gemini Live bidirectional WebSocket translation.
- Transparent, resizable, always-on-top HUD with a minimise button.
- Closing either window hides it; the process remains in the Windows notification area.
- Tray actions for showing windows, starting/stopping translation and quitting.
- Manual HTTP/HTTPS proxy configuration shared by HTTPS and WSS requests.
- System proxy mode is enabled by default and reads the current Windows Internet Settings proxy.
- Gemini API key and proxy password storage in Windows Credential Manager.
- Translated PCM16 audio playback with volume control.
- Native Windows process-loopback capture excludes the LiveBuddy process tree, allowing source capture and translated speech playback to run continuously at the same time.
- Simplified Chinese UI enabled by default with a light visual theme.

## Requirements

- Windows 10 or Windows 11 (64-bit).
- Go 1.25 or newer.
- Node.js and npm.
- MinGW-w64/GCC available on `PATH` because miniaudio uses cgo.
- Microsoft Edge WebView2 Runtime.
- Wails v3 CLI `v3.0.0-alpha2.117`.

Install the Wails CLI:

```powershell
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0-alpha2.117
```

## Development

```powershell
cd windows-app\LiveBuddy
wails3 dev
```

## Build

```powershell
cd windows-app\LiveBuddy
wails3 task build CGO_ENABLED=1
```

The executable is written to `bin/livebuddy.exe`.

When translated speech is enabled, system audio uses Windows process-loopback capture and excludes the LiveBuddy process tree. This mirrors the macOS `excludesCurrentProcessAudio` path: translated speech is never sent back to Gemini, and source capture does not pause during playback. Process-loopback requires Windows 10 build 20348 or newer; Windows 11 is supported.

Create an NSIS installer:

```powershell
wails3 task package CGO_ENABLED=1 INSTALL_SCOPE=user
```

## Proxy

The default proxy mode follows Windows system proxy settings. You may switch to direct connection or configure a manual HTTP proxy such as:

```text
http://127.0.0.1:7890
```

Gemini HTTPS requests and the Live WebSocket use the same proxy. WSS uses an HTTP `CONNECT` tunnel. TLS verification remains enabled.

## Runtime behaviour

- HUD minimise sends the HUD to the taskbar without stopping translation.
- HUD close hides the HUD to the notification area.
- Opening settings minimises a visible HUD; closing settings restores that HUD.
- Translation continues while both windows are hidden.
- Only **Quit LiveBuddy** in the tray menu terminates the process.
