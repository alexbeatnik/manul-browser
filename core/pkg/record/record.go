// Package record implements the `manul record <URL>` subcommand for Manul Browser.
//
// It opens a URL, records what the person does on every document the page
// loads until they press Enter, then writes a .hunt file from the events.
package record

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/alexbeatnik/manul-browser/core/pkg/browser"
	"github.com/alexbeatnik/manul-browser/core/pkg/dsl"
	"github.com/alexbeatnik/manul-browser/core/pkg/utils"
)

// RECORDER_JS runs in every document the page loads, before the document's
// own scripts, and sends each interaction to the engine as it happens: a
// click that leaves the page is recorded before the page goes. It was
// evaluated once in the first document and read back from it at the end, so
// nothing done after a link or a reload was recorded, and nothing at all
// when the page had moved on by then.
const RECORDER_JS = `function (send) {
  if (window.__manulRecorder) return;
  window.__manulRecorder = true;
  function push(type, data) {
    send(JSON.stringify({type: type, data: data, time: Date.now()}));
  }
  document.addEventListener('click', function(e){
    var el = e.target;
    var text = (el.innerText || el.textContent || '').replace(/\s+/g, ' ').trim();
    if (!text) text = el.getAttribute('aria-label') || el.getAttribute('title') || '';
    if (text && text.length <= 80) push('click', {target: text, tag: el.tagName});
  }, true);
  document.addEventListener('input', function(e){
    var el = e.target;
    var label = el.getAttribute('aria-label') || el.getAttribute('placeholder') || el.getAttribute('name') || '';
    if (label) push('fill', {target: label, value: el.value});
  }, true);
  document.addEventListener('keydown', function(e){
    if (e.key === 'Enter') push('press', {key: 'Enter'});
  }, true);
}`

// Event is a single recorded interaction.
type Event struct {
	Type string                 `json:"type"`
	Data map[string]interface{} `json:"data"`
	Time int64                  `json:"time"`
}

func eventToDSL(ev Event) string {
	switch ev.Type {
	// Labels and values are quoted as the parser reads them back
	// (dsl.Quote): written between single quotes whatever they held, a value
	// ending in an apostrophe lost it.
	case "click":
		target := oneLine(fmt.Sprint(ev.Data["target"]))
		tag := fmt.Sprint(ev.Data["tag"])
		if strings.ToUpper(tag) == "A" {
			return fmt.Sprintf("Click the %s link", dsl.Quote(target))
		}
		return fmt.Sprintf("Click the %s button", dsl.Quote(target))
	case "fill":
		target := oneLine(fmt.Sprint(ev.Data["target"]))
		value := fmt.Sprint(ev.Data["value"])
		step := fmt.Sprintf("Fill %s field with %s", dsl.Quote(target), dsl.Quote(oneLine(value)))
		if strings.ContainsAny(value, "\r\n") {
			// A step is one line. The text area's line breaks split the
			// step, and the half after the first was not a command.
			step += "  # its line breaks are written as spaces"
		}
		return step
	case "press":
		key := fmt.Sprint(ev.Data["key"])
		return fmt.Sprintf("PRESS %s", key)
	default:
		return ""
	}
}

// oneLine is s with its line breaks as spaces.
func oneLine(s string) string {
	return strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(s)
}

func buildHunt(url string, events []Event) string {
	lines := []string{
		fmt.Sprintf("@context: Auto-generated recording for %s", url),
		"@title: recorded-mission",
		"",
		fmt.Sprintf("STEP 1:\n    NAVIGATE to %s", url),
		"",
	}
	step := 2
	// Where the fill being typed right now sits in lines, and which field it is.
	fillLine, fillStep, fillTarget := -1, 0, ""
	for _, ev := range events {
		action := eventToDSL(ev)
		if action == "" {
			continue
		}
		target := fmt.Sprint(ev.Data["target"])
		if ev.Type == "fill" && fillLine >= 0 && fillTarget == target {
			// The page reports an input event per keystroke, so one field
			// arrives as "a", "ad", "adm"… and what it ends up holding is the
			// last of them. Keeping the first recorded a single letter.
			lines[fillLine] = fmt.Sprintf("STEP %d:\n    %s", fillStep, action)
			continue
		}
		lines = append(lines, fmt.Sprintf("STEP %d:\n    %s", step, action))
		if ev.Type == "fill" {
			fillLine, fillStep, fillTarget = len(lines)-1, step, target
		} else {
			fillLine = -1
		}
		lines = append(lines, "")
		step++
	}
	lines = append(lines, "DONE.")
	return strings.Join(lines, "\n") + "\n"
}

// Run is the entry point for `manul record <URL>`.
func Run(ctx context.Context, url, outputFile string, headless bool, browserName string) error {
	url = utils.WithScheme(url)

	opts := browser.DefaultLaunchOptions()
	opts.Browser = browserName
	opts.Headless = headless
	engine, err := browser.NormalizeEngine(browserName)
	if err != nil {
		return err
	}
	proc, err := browser.Launch(ctx, opts)
	if err != nil {
		return fmt.Errorf("launch browser: %w", err)
	}
	defer proc.Close()

	b := browser.Connect(proc.Endpoint())
	page, err := b.FirstPage(ctx)
	if err != nil {
		return fmt.Errorf("connect to page: %w", err)
	}
	defer page.Close()

	messenger, ok := page.(browser.Messenger)
	if !ok {
		return fmt.Errorf("record: this browser's pages cannot report what is done on them")
	}
	var (
		mu     sync.Mutex
		events []Event
	)
	stop, err := messenger.OnEveryDocument(ctx, RECORDER_JS, func(msg string) {
		var ev Event
		if json.Unmarshal([]byte(msg), &ev) == nil {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		}
	})
	if err != nil {
		return fmt.Errorf("install recorder: %w", err)
	}

	fmt.Printf("\n🎬 Manul Recorder — recording %s\n", url)
	fmt.Println("   Browser:", engine, "| Headless:", headless)
	fmt.Println("   Interact with the page, then press Enter in the terminal to stop.")

	if err := page.Navigate(ctx, url); err != nil {
		stop()
		return fmt.Errorf("navigate: %w", err)
	}

	// Wait for user to press Enter
	fmt.Println("\n   Recording… (press Enter to stop)")
	if err := waitForEnter(ctx, os.Stdin); err != nil {
		stop()
		return fmt.Errorf("recording stopped, nothing written: %w", err)
	}
	stop()

	mu.Lock()
	events = append([]Event(nil), events...)
	mu.Unlock()
	fmt.Printf("   Captured %d event(s).\n", len(events))

	huntText := buildHunt(url, events)
	absOut, _ := filepath.Abs(outputFile)
	_ = os.MkdirAll(filepath.Dir(absOut), 0755)
	if err := os.WriteFile(absOut, []byte(huntText), 0644); err != nil {
		return fmt.Errorf("write output: %w", err)
	}

	fmt.Printf("\n✅ Recording saved → %s\n", absOut)
	fmt.Println(strings.Repeat("─", 60))
	fmt.Println(huntText)
	fmt.Println(strings.Repeat("─", 60))
	return nil
}

// waitForEnter returns when a line, or the end of the input, comes from in,
// or with ctx's error when ctx ends first. The read went on after a
// cancelled run, and the recording waited for a key that might never come.
func waitForEnter(ctx context.Context, in io.Reader) error {
	read := make(chan struct{})
	go func() {
		_, _ = bufio.NewReader(in).ReadString('\n')
		close(read)
	}()
	select {
	case <-read:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
