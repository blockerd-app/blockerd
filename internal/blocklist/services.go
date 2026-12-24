package blocklist

import "strings"

// ServiceDef describes one curated app/service that can be blocked in 1 click.
type ServiceDef struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Group       string   `json:"group"`
	Description string   `json:"description"`
	Domains     []string `json:"domains"`
}

// SafeSearchDef describes a DNS-enforced SafeSearch or Restricted Mode engine.
type SafeSearchDef struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Description    string   `json:"description"`
	TargetStrict   string   `json:"target_strict"`
	TargetModerate string   `json:"target_moderate,omitempty"`
	SupportsModes  bool     `json:"supports_modes"`
	Domains        []string `json:"domains"`
}

// TargetFor returns the DNS CNAME rewrite target for mode ("strict" or "moderate").
func (d SafeSearchDef) TargetFor(mode string) string {
	if d.SupportsModes && strings.EqualFold(strings.TrimSpace(mode), "moderate") && d.TargetModerate != "" {
		return d.TargetModerate
	}
	return d.TargetStrict
}

var defaultServices = []ServiceDef{
	// Social Media
	{
		ID:          "tiktok",
		Name:        "TikTok",
		Group:       "Social Media",
		Description: "Short-form video app, web player, and ByteDance media CDNs.",
		Domains: []string{
			"tiktok.com", "tiktokv.com", "tiktokcdn.com", "tiktokcdn-us.com", "tiktokcdn-eu.com",
			"tiktokw.us", "ttwstatic.com", "musical.ly", "byteoversea.com", "ibytedtos.com",
			"ibyteimg.com", "ipstatp.com", "muscdn.com", "sgpstatp.com",
		},
	},
	{
		ID:          "instagram",
		Name:        "Instagram",
		Group:       "Social Media",
		Description: "Instagram web, mobile app, Reels, and CDN endpoints.",
		Domains:     []string{"instagram.com", "cdninstagram.com", "ig.me", "igcdn.com"},
	},
	{
		ID:          "facebook",
		Name:        "Facebook",
		Group:       "Social Media",
		Description: "Facebook web, Messenger web, and Meta social CDN domains.",
		Domains:     []string{"facebook.com", "fb.com", "fb.me", "fbcdn.net", "fbsbx.com", "messenger.com"},
	},
	{
		ID:          "x",
		Name:        "X (Twitter)",
		Group:       "Social Media",
		Description: "X / Twitter web, mobile app, t.co links, and media CDNs.",
		Domains:     []string{"x.com", "twitter.com", "twimg.com", "t.co", "twttr.com"},
	},
	{
		ID:          "reddit",
		Name:        "Reddit",
		Group:       "Social Media",
		Description: "Reddit web, mobile app, image/video hosting, and shortlinks.",
		Domains:     []string{"reddit.com", "redd.it", "redditmedia.com", "redditstatic.com", "reddituploads.com"},
	},
	{
		ID:          "snapchat",
		Name:        "Snapchat",
		Group:       "Social Media",
		Description: "Snapchat app, Snap Map, Stories, and media CDNs.",
		Domains:     []string{"snapchat.com", "sc-cdn.net", "snap-dev.net", "snapkit.co", "snap.com"},
	},
	{
		ID:          "pinterest",
		Name:        "Pinterest",
		Group:       "Social Media",
		Description: "Pinterest boards, pins, and image CDN.",
		Domains:     []string{"pinterest.com", "pinimg.com", "pin.it"},
	},

	// Video & Streaming
	{
		ID:          "youtube",
		Name:        "YouTube",
		Group:       "Video & Streaming",
		Description: "YouTube web, mobile app, Shorts, and video streaming servers.",
		Domains: []string{
			"youtube.com", "youtu.be", "googlevideo.com", "ytimg.com", "yt.be",
			"youtube-nocookie.com", "youtubei.googleapis.com", "youtube.googleapis.com",
		},
	},
	{
		ID:          "netflix",
		Name:        "Netflix",
		Group:       "Video & Streaming",
		Description: "Netflix web, TV/mobile apps, and Open Connect streaming CDNs.",
		Domains:     []string{"netflix.com", "nflxvideo.net", "nflximg.net", "nflximg.com", "nflxso.net", "nflxext.com"},
	},
	{
		ID:          "twitch",
		Name:        "Twitch",
		Group:       "Video & Streaming",
		Description: "Twitch live streams, chat, clips, and video delivery.",
		Domains:     []string{"twitch.tv", "ttvnw.net", "jtvnw.net", "twitchcdn.net", "ext-twitch.tv"},
	},
	{
		ID:          "disneyplus",
		Name:        "Disney+",
		Group:       "Video & Streaming",
		Description: "Disney+ streaming apps, catalog, and BAMGrid video CDN.",
		Domains:     []string{"disneyplus.com", "disney-plus.net", "bamgrid.com", "dssott.com", "disneystreaming.com"},
	},
	{
		ID:          "spotify",
		Name:        "Spotify",
		Group:       "Video & Streaming",
		Description: "Spotify music, podcasts, web player, and audio CDNs.",
		Domains:     []string{"spotify.com", "scdn.co", "spotifycdn.com", "spoti.fi", "audio-ak-spotify-com.akamaized.net"},
	},

	// Gaming
	{
		ID:          "roblox",
		Name:        "Roblox",
		Group:       "Gaming",
		Description: "Roblox platform, game servers, Studio, and asset CDNs.",
		Domains:     []string{"roblox.com", "rbxcdn.com", "rbx.com", "robloxlabs.com", "rbxinfra.net"},
	},
	{
		ID:          "minecraft",
		Name:        "Minecraft",
		Group:       "Gaming",
		Description: "Minecraft Realms, Mojang services, and game downloads.",
		Domains:     []string{"minecraft.net", "mojang.com", "minecraftservices.com", "minecraft-services.net"},
	},
	{
		ID:          "steam",
		Name:        "Steam",
		Group:       "Gaming",
		Description: "Steam store, community, matchmaking, and game download CDNs.",
		Domains:     []string{"steampowered.com", "steamcommunity.com", "steamstatic.com", "steamcontent.com", "steamgames.com"},
	},
	{
		ID:          "epicgames",
		Name:        "Epic Games & Fortnite",
		Group:       "Gaming",
		Description: "Epic Games Store, Launcher, Fortnite, and Unreal services.",
		Domains:     []string{"epicgames.com", "epicgames.dev", "fortnite.com", "unrealengine.com", "ol.epicgames.com"},
	},

	// Messaging
	{
		ID:          "discord",
		Name:        "Discord",
		Group:       "Messaging",
		Description: "Discord voice/text chat, invites, and media attachments.",
		Domains:     []string{"discord.com", "discord.gg", "discordapp.com", "discordapp.net", "discord.media", "discordcdn.com"},
	},
	{
		ID:          "whatsapp",
		Name:        "WhatsApp",
		Group:       "Messaging",
		Description: "WhatsApp messaging, calls, Web, and media servers.",
		Domains:     []string{"whatsapp.com", "whatsapp.net", "wa.me"},
	},
	{
		ID:          "telegram",
		Name:        "Telegram",
		Group:       "Messaging",
		Description: "Telegram web/desktop apps, t.me links, and CDN endpoints.",
		Domains:     []string{"telegram.org", "t.me", "telegram.me", "tdesktop.com", "telegra.ph", "telesco.pe"},
	},

	// AI Assistants
	{
		ID:          "chatgpt",
		Name:        "ChatGPT / OpenAI",
		Group:       "AI Assistants",
		Description: "ChatGPT web/mobile apps, OpenAI API, and Sora.",
		Domains:     []string{"chatgpt.com", "openai.com", "oaistatic.com", "oaiusercontent.com", "sora.com"},
	},
	{
		ID:          "claude",
		Name:        "Claude / Anthropic",
		Group:       "AI Assistants",
		Description: "Claude web/desktop apps and Anthropic API endpoints.",
		Domains:     []string{"claude.ai", "anthropic.com", "claudeusercontent.com"},
	},
}

var googleSafeSearchDomains = []string{
	"google.com", "www.google.com",
	"google.co.uk", "www.google.co.uk",
	"google.ca", "www.google.ca",
	"google.com.au", "www.google.com.au",
	"google.de", "www.google.de",
	"google.fr", "www.google.fr",
	"google.es", "www.google.es",
	"google.it", "www.google.it",
	"google.nl", "www.google.nl",
	"google.co.in", "www.google.co.in",
	"google.co.jp", "www.google.co.jp",
	"google.com.br", "www.google.com.br",
	"google.com.mx", "www.google.com.mx",
	"google.com.sg", "www.google.com.sg",
	"google.se", "www.google.se",
	"google.ch", "www.google.ch",
	"google.pl", "www.google.pl",
	"google.ie", "www.google.ie",
	"google.co.nz", "www.google.co.nz",
}

var defaultSafeSearch = []SafeSearchDef{
	{
		ID:           "google",
		Name:         "Google SafeSearch",
		Description:  "Forces SafeSearch on Google Search across google.com and major regional Google domains.",
		TargetStrict: "forcesafesearch.google.com",
		Domains:      googleSafeSearchDomains,
	},
	{
		ID:             "youtube",
		Name:           "YouTube Restricted Mode",
		Description:    "Enforces YouTube Restricted Mode (Strict or Moderate) for web and mobile apps.",
		TargetStrict:   "restrict.youtube.com",
		TargetModerate: "restrictmoderate.youtube.com",
		SupportsModes:  true,
		Domains: []string{
			"youtube.com", "www.youtube.com", "m.youtube.com",
			"youtubei.googleapis.com", "youtube.googleapis.com", "www.youtube-nocookie.com",
		},
	},
	{
		ID:           "bing",
		Name:         "Bing SafeSearch",
		Description:  "Enforces strict SafeSearch on Bing web, image, and video search.",
		TargetStrict: "strict.bing.com",
		Domains:      []string{"bing.com", "www.bing.com"},
	},
	{
		ID:           "duckduckgo",
		Name:         "DuckDuckGo SafeSearch",
		Description:  "Routes DuckDuckGo search queries through safe.duckduckgo.com.",
		TargetStrict: "safe.duckduckgo.com",
		Domains:      []string{"duckduckgo.com", "www.duckduckgo.com"},
	},
	{
		ID:           "pixabay",
		Name:         "Pixabay SafeSearch",
		Description:  "Filters adult/explicit images on Pixabay via safesearch.pixabay.com.",
		TargetStrict: "safesearch.pixabay.com",
		Domains:      []string{"pixabay.com", "www.pixabay.com"},
	},
}

// DefaultServices returns the curated catalog of 1-click blockable apps/services.
func DefaultServices() []ServiceDef {
	out := make([]ServiceDef, len(defaultServices))
	for i, s := range defaultServices {
		s.Domains = append([]string(nil), s.Domains...)
		out[i] = s
	}
	return out
}

// ServiceByID looks up a curated service definition by ID.
func ServiceByID(id string) (ServiceDef, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	for _, s := range defaultServices {
		if s.ID == id {
			s.Domains = append([]string(nil), s.Domains...)
			return s, true
		}
	}
	return ServiceDef{}, false
}

// DefaultSafeSearch returns all supported DNS-enforced SafeSearch / Restricted Mode engines.
func DefaultSafeSearch() []SafeSearchDef {
	out := make([]SafeSearchDef, len(defaultSafeSearch))
	for i, s := range defaultSafeSearch {
		s.Domains = append([]string(nil), s.Domains...)
		out[i] = s
	}
	return out
}

// SafeSearchByID looks up a SafeSearch engine definition by ID.
func SafeSearchByID(id string) (SafeSearchDef, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	for _, s := range defaultSafeSearch {
		if s.ID == id {
			s.Domains = append([]string(nil), s.Domains...)
			return s, true
		}
	}
	return SafeSearchDef{}, false
}
