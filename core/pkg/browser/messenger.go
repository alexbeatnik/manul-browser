package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/alexbeatnik/manul-browser/core/pkg/bidi"
)

// OnEveryDocument, over CDP: a binding (Runtime.addBinding) is the send, and
// it outlives navigation; each call of it arrives as Runtime.bindingCalled on
// the page's connection.
func (p *CDPPage) OnEveryDocument(ctx context.Context, fn string, handle func(string)) (func(), error) {
	name := fmt.Sprintf("__manulSend%d", messengerSeq.Add(1))
	sub := p.conn.Subscribe()
	// Chrome reports a binding's calls only to a client with Runtime on.
	if _, err := p.conn.Call(ctx, "Runtime.enable", nil); err != nil {
		sub.Close()
		return nil, fmt.Errorf("browser: enable runtime: %w", err)
	}
	if _, err := p.conn.Call(ctx, "Runtime.addBinding", map[string]any{"name": name}); err != nil {
		sub.Close()
		return nil, fmt.Errorf("browser: add binding: %w", err)
	}
	src := "(" + fn + ")(function (s) { window['" + name + "'](String(s)); })"
	if _, err := p.conn.Call(ctx, "Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": src}); err != nil {
		sub.Close()
		return nil, fmt.Errorf("browser: add script: %w", err)
	}
	go func() {
		for m := range sub.C() {
			// An attached frame's session reports its own calls; the
			// binding is the page's.
			if m.Method != "Runtime.bindingCalled" || m.SessionID != "" {
				continue
			}
			var ev struct {
				Name    string `json:"name"`
				Payload string `json:"payload"`
			}
			if json.Unmarshal(m.Params, &ev) == nil && ev.Name == name {
				handle(ev.Payload)
			}
		}
	}()
	return sub.Close, nil
}

// OnEveryDocument, over BiDi: a preload script given a channel, whose
// messages arrive as script.message on the browser's one connection.
func (p *BiDiPage) OnEveryDocument(ctx context.Context, fn string, handle func(string)) (func(), error) {
	channel := fmt.Sprintf("manul-%s-%d", p.contextID, messengerSeq.Add(1))
	sub := p.conn.Subscribe()
	subID, err := bidi.SubscribeEvents(ctx, p.conn, []string{"script.message"}, []string{p.contextID})
	if err != nil {
		sub.Close()
		return nil, fmt.Errorf("browser: subscribe script.message: %w", err)
	}
	raw, err := p.conn.Call(ctx, "script.addPreloadScript", map[string]any{
		"functionDeclaration": fn,
		"arguments":           []any{map[string]any{"type": "channel", "value": map[string]any{"channel": channel}}},
		"contexts":            []string{p.contextID},
	})
	if err != nil {
		sub.Close()
		return nil, fmt.Errorf("browser: add preload script: %w", err)
	}
	var added struct {
		Script string `json:"script"`
	}
	_ = json.Unmarshal(raw, &added)
	go func() {
		for m := range sub.C() {
			if m.Method != "script.message" {
				continue
			}
			var ev struct {
				Channel string `json:"channel"`
				Data    struct {
					Type  string `json:"type"`
					Value string `json:"value"`
				} `json:"data"`
			}
			if json.Unmarshal(m.Params, &ev) == nil && ev.Channel == channel && ev.Data.Type == "string" {
				handle(ev.Data.Value)
			}
		}
	}()
	return func() {
		sub.Close()
		// The connection is the browser's, shared with other pages: the
		// script and the subscription go with the recording, not with the
		// connection.
		rctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = bidi.RemovePreloadScript(rctx, p.conn, added.Script)
		_ = bidi.Unsubscribe(rctx, p.conn, subID)
	}, nil
}
