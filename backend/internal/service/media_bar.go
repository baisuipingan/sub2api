package service

import (
	"encoding/json"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

// Media bar icons shipped with the console. The order matches the OxaPay
// contact rail (X, Telegram, Discord, YouTube, RSS) followed by QQ, WeChat
// and Feishu.
var mediaBarIcons = []string{
	"x",
	"telegram",
	"discord",
	"youtube",
	"rss",
	"qq",
	"wechat",
	"feishu",
}

var mediaBarIconSet = func() map[string]struct{} {
	set := make(map[string]struct{}, len(mediaBarIcons))
	for _, icon := range mediaBarIcons {
		set[icon] = struct{}{}
	}
	return set
}()

// MediaBarIconAllowed reports whether icon is one of the built-in rail icons.
func MediaBarIconAllowed(icon string) bool {
	_, ok := mediaBarIconSet[strings.TrimSpace(icon)]
	return ok
}

// MediaBarURLAllowed reports whether raw is an absolute http(s) URL.
func MediaBarURLAllowed(raw string) bool {
	return config.ValidateAbsoluteHTTPURL(strings.TrimSpace(raw)) == nil
}

type mediaBarItem struct {
	ID        string `json:"id"`
	Icon      string `json:"icon"`
	Label     string `json:"label"`
	URL       string `json:"url"`
	SortOrder int    `json:"sort_order"`
}

// DisplayableMediaBarJSON keeps items that have a built-in icon and an
// absolute http(s) link. Incomplete rows stay in admin settings but are not
// published.
func DisplayableMediaBarJSON(raw string) json.RawMessage {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" {
		return json.RawMessage("[]")
	}
	var items []mediaBarItem
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return json.RawMessage("[]")
	}
	visible := make([]mediaBarItem, 0, len(items))
	for _, item := range items {
		item.Icon = strings.TrimSpace(item.Icon)
		item.Label = strings.TrimSpace(item.Label)
		item.URL = strings.TrimSpace(item.URL)
		if !MediaBarIconAllowed(item.Icon) || !MediaBarURLAllowed(item.URL) {
			continue
		}
		visible = append(visible, item)
	}
	if len(visible) == 0 {
		return json.RawMessage("[]")
	}
	encoded, err := json.Marshal(visible)
	if err != nil {
		return json.RawMessage("[]")
	}
	return encoded
}

// PublicMediaBarPayload hides the rail unless it is enabled and has at least
// one icon-and-link pair.
func PublicMediaBarPayload(enabled bool, raw string) (bool, json.RawMessage) {
	if !enabled {
		return false, json.RawMessage("[]")
	}
	items := DisplayableMediaBarJSON(raw)
	if string(items) == "[]" {
		return false, json.RawMessage("[]")
	}
	return true, items
}
