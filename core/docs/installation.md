# Installation

> **Manul Browser 0.2.2**

## Requirements

| Requirement | Version | Notes |
|-------------|---------|-------|
| **Go** | 1.26+ | Build-time only — the artifact is a single static binary |
| **Google Chrome / Chromium** | any recent | Must be on `PATH` (or set `--channel` / `--executable-path`) — the engine drives it directly over CDP |
| **OS** | Linux, macOS, Windows | All three platforms supported |

No Playwright, no Node.js, no Python, no bundled browser download — the only external Go dependency is `gorilla/websocket`.

**Optional:**

| Tool | Purpose |
|------|---------|
| **make** | Convenience build/install targets |

## Build & Install

```bash
git clone https://github.com/alexbeatnik/manul-browser.git
cd manul-browser/core

make build            # → ./manul
make install          # → ~/.local/bin/manul (user-local)
make install-system   # → /usr/local/bin/manul (system-wide)
```

Or with Go directly:

```bash
go build -o manul ./cmd/manul
```

Or straight from the module:

```bash
go install github.com/alexbeatnik/manul-browser/core/cmd/manul@latest
```

> Expose the binary as a PATH command named `manul` — editor extensions and automation tooling look it up by that name.

Verify the build:

```bash
go test ./...        # full unit + synthetic suite (no network needed)
```

## Configuration File

Create `manul.config.json` in your project root (read from the CWD). All keys are optional:

```json
{
  "browser": "chromium",
  "headless": false
}
```

Layering: **CLI flags → `MANUL_*` env vars → JSON file → defaults**. See [README_DEV.md → Configuration](../README_DEV.md#%EF%B8%8F-configuration-manulconfigjson) for the full key table.

## Verifying the Installation

```bash
# Check the CLI is available
manul --help
manul --version      # → manul 0.2.2

# Run a quick smoke test
echo '@context: Quick test
@title: Smoke

STEP 1: Open example.com
    NAVIGATE to https://example.com
    VERIFY that "Example Domain" is present

DONE.' > smoke.hunt

manul smoke.hunt
```

## Troubleshooting

| Problem | Solution |
|---------|----------|
| `manul: command not found` | Run `make install` and ensure `~/.local/bin` is on `PATH`, or use `./manul`. |
| Chrome/Chromium not found | Install Google Chrome or Chromium and ensure it is on `PATH` (or set `--executable-path` / `MANUL_CHANNEL`). |
| Sandbox errors on Linux/CI | Add `--no-sandbox` via `MANUL_BROWSER_ARGS`. |
| Attach instead of launch | Start Chrome with `--remote-debugging-port=9222` and pass `--cdp http://127.0.0.1:9222`. |
| An antivirus flags or deletes `manul` | See [Antivirus warnings](#antivirus-warnings) below. |

## Antivirus warnings

Antivirus products sometimes flag a Go program they have not seen before. The
[Go FAQ](https://go.dev/doc/faq#virus) says this happens often on Windows and
is almost always a false positive. One engine on VirusTotal flagged the Windows
builds of 0.1.3 and 0.1.4 made with their symbol tables stripped, and passed
the same code built with them. Release binaries have kept their symbols since
0.1.4, and since 0.2.2 the Windows ones also carry a version block and a
manifest. They are not code-signed yet.

If yours is flagged:

1. **Check that the file is the one released.** Compare the archive you
   downloaded with `SHA256SUMS.txt` on its GitHub release page. PyPI and npm
   list the hashes of their wheels and packages.
2. **Report it to the vendor as a false positive.** Microsoft Defender:
   <https://www.microsoft.com/wdsi/filesubmission>. Every other vendor: the
   list of [false positive contacts](https://docs.virustotal.com/docs/false-positive-contacts)
   VirusTotal keeps. Include the name of the detection, the release URL and,
   if there is one, a link to the file's VirusTotal report. Uploading a file
   to VirusTotal shares it with every vendor and every VirusTotal user, which
   is fine for a release binary and not for a build of your own work.
3. **Add an exclusion** for the file or its folder if you trust it and
   cannot wait for the vendor.

What a behaviour monitor may notice is what every browser-automation tool
does, and nothing more:

- it starts the Chrome, Chromium, Edge or Firefox already installed, with
  `--remote-debugging-port` and a new profile in the temporary directory
  (`manul-chrome-*` or `manul-firefox-*`), and deletes the profile when it
  closes the browser;
- it talks to that browser over a WebSocket on `127.0.0.1`;
- it writes the new profile's preferences, to turn off the password manager,
  autofill and first-run screens.

It downloads nothing at run time, installs nothing and starts nothing at
login. It reads no browser profile of yours unless you pass one with
`--user-data-dir` or attach with `--cdp` to a browser you started.
