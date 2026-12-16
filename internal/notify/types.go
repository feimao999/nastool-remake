package notify

import "time"

const (
	EventDownload  = "download"
	EventTransfer  = "transfer"
	EventSubscribe = "subscribe"
	EventOffline   = "offline"

	ChannelNtfy     = "ntfy"
	ChannelTelegram = "telegram"
	ChannelWebhook  = "webhook"

	SecretUnchangedMarker = "__UNCHANGED__"
	DefaultOfflineWindow  = 15 * time.Minute
)

// AllEvents lists supported notification event keys in UI display order.
var AllEvents = []string{EventDownload, EventTransfer, EventSubscribe, EventOffline}

// Channel represents a persisted notification provider channel.
type Channel struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Type      string            `json:"type"` // "ntfy" | "telegram" | "webhook"
	Enabled   bool              `json:"enabled"`
	Events    []string          `json:"events"`
	Config    map[string]string `json:"config"`
	HasToken  bool              `json:"hasToken"`
	CreatedAt string            `json:"createdAt"`
	UpdatedAt string            `json:"updatedAt"`
}

// Message holds payload fields for outbound notifications.
type Message struct {
	Event          string `json:"event"`
	Title          string `json:"title"`
	Text           string `json:"text"`
	SimplifiedText string `json:"simplifiedText,omitempty"`
	Image          string `json:"image,omitempty"`
	PosterImage    string `json:"posterImage,omitempty"`
	LinkURL        string `json:"url,omitempty"`
	IsAlert        bool   `json:"isAlert,omitempty"`
}

// DeliveryLog records one outbound notification attempt or deduplication outcome.
type DeliveryLog struct {
	ID          int64  `json:"id"`
	ChannelID   string `json:"channelId"`
	ChannelName string `json:"channelName"`
	ChannelType string `json:"channelType"`
	EventType   string `json:"eventType"`
	Title       string `json:"title"`
	Message     string `json:"message"`
	Status      string `json:"status"` // "sent" | "failed" | "deduped"
	Error       string `json:"error,omitempty"`
	CreatedAt   string `json:"createdAt"`
}
