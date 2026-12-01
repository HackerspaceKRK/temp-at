package main

type Config struct {
	Frigate     FrigateConfig     `yaml:"frigate"`
	MQTT        MQTTConfig        `yaml:"mqtt"`
	Rooms       []RoomConfig      `yaml:"rooms"`
	Oidc        *OidcConfig       `yaml:"oidc"`
	Database    DatabaseConfig    `yaml:"database"`
	Web         WebConfig         `yaml:"web"`
	SpaceAPI    SpaceAPIConfig    `yaml:"spaceapi"`
	Branding    BrandingConfig    `yaml:"branding"`
	Tablet      TabletConfig      `yaml:"tablet"`
	Phabricator PhabricatorConfig `yaml:"phabricator"`
	// Dhcp is optional. When nil, the DHCP lease tracking feature is disabled
	// and the /api/v1/dhcp/leases endpoint returns 503.
	Dhcp *DhcpConfig `yaml:"dhcp"`
	// BambuPrinters optionally configures Bambu Labs 3D printers to monitor. Each
	// printer is polled over its own TLS MQTT broker and exposed as a "printer"
	// virtual device (whose state is never persisted to the database).
	BambuPrinters []BambuPrinterConfig `yaml:"bambu_printers"`
	// AnycubicPrinters optionally configures Anycubic resin printers (Photon Mono
	// X etc.) polled over their plain-TCP "uart-wifi" protocol. Each is exposed
	// as a "printer" vdev referenced from a room entity.
	AnycubicPrinters []AnycubicPrinterConfig `yaml:"anycubic_printers"`
	// ExitBoard optionally drives an MQTT-based exit status panel. When nil the
	// feature is disabled.
	ExitBoard *ExitBoardConfig `yaml:"exit_board"`
	// NavLinks are optional custom links shown in the main navbar. They open in a
	// new tab and render with an external-link icon.
	NavLinks []NavLinkConfig `yaml:"nav_links"`

	// ExtraPowerMeters are power sensors shown as their own series in the power
	// usage chart without belonging to a room (e.g. servers, heating).
	ExtraPowerMeters []ExtraPowerMeterConfig `yaml:"extra_power_meters"`

	// EmergencyEntry optionally enables the /emergency-entry page, which lets
	// members open doors from the hackerspace network. When nil it is disabled.
	EmergencyEntry *EmergencyEntryConfig `yaml:"emergency_entry"`

	// AudioSystem optionally configures the Amdusias audio system WebSocket
	// endpoint shown on the Sound System page.
	AudioSystem *AudioSystemConfig `yaml:"audio_system"`
}

// EmergencyEntryConfig configures the emergency door-opening feature. A user
// may open a door only when connecting from one of AllowedSubnets, belonging
// to one of RequiredGroups and holding a non-expired membership.
type EmergencyEntryConfig struct {
	// AllowedSubnets are CIDRs from which the feature may be used.
	AllowedSubnets []string `yaml:"allowed_subnets"`
	// RequiredGroups are OIDC groups; the user must belong to at least one.
	// Empty means any logged-in (non-tablet) user.
	RequiredGroups []string             `yaml:"required_groups"`
	Doors          []EmergencyEntryDoor `yaml:"doors"`
}

// EmergencyEntryDoor is a door that is opened by firing an HTTP request from
// the backend. URL is a text/template with a .Username field.
type EmergencyEntryDoor struct {
	ID            string          `yaml:"id"`
	Name          string          `yaml:"name"`
	LocalizedName LocalizedString `yaml:"localized_name"`
	Method        string          `yaml:"method"` // default POST
	URL           string          `yaml:"url"`
}

// NavLinkConfig is a single custom navbar link. It is serialized to the frontend
// via /api/v1/app-config, hence the json tags.
type NavLinkConfig struct {
	Name          string          `yaml:"name" json:"name"`
	LocalizedName LocalizedString `yaml:"localized_name" json:"localized_name,omitempty"`
	URL           string          `yaml:"url" json:"url"`
}

// ExitBoardConfig configures the exit-board publisher. For each room a status
// code (0/1/2) is published to <MQTTPrefix>/<room_id>:
//   - 0: all windows closed and all lights/sockets off
//   - 1: all windows closed, at least one light or socket on
//   - 2: at least one window open (takes priority over lights)
//
// Lights/sockets are entities with representation "light" or "socket"; windows
// are any contact-type virtual devices in the room.
type ExitBoardConfig struct {
	// MQTTPrefix is the topic prefix, e.g. "exit_board" -> "exit_board/living_room".
	MQTTPrefix string `yaml:"mqtt_prefix"`
}

// BambuPrinterConfig describes a single Bambu Labs printer reachable over its
// local MQTT interface (TLS, self-signed cert). It is exposed as a virtual
// device whose ID is referenced from a room's entities.
type BambuPrinterConfig struct {
	ID           string `yaml:"id"`            // vdev id, also used in room entities
	SerialNumber string `yaml:"serial_number"` // MQTT topic: device/<serial>/report
	Host         string `yaml:"host"`
	Port         int    `yaml:"port"`      // default 8883 (MQTT)
	FtpPort      int    `yaml:"ftp_port"`  // default 990 (implicit FTPS, for thumbnails)
	RtspPort     int    `yaml:"rtsp_port"` // default 322 (RTSPS camera stream)
	Username     string `yaml:"username"`  // typically "bblp"
	Password     string `yaml:"password"`
	PasswordFile string `yaml:"password_file"`
	// InsecureSkipVerify accepts the printer's self-signed TLS certificate
	// (equivalent to mosquitto_sub --insecure). Usually required.
	InsecureSkipVerify bool `yaml:"insecure_skip_verify"`
}

// AnycubicPrinterConfig describes an Anycubic printer reachable over its LAN
// TCP interface (port 6000 by default, no authentication).
type AnycubicPrinterConfig struct {
	ID   string `yaml:"id"` // vdev id, also used in room entities
	Host string `yaml:"host"`
	Port int    `yaml:"port"` // default 6000
}

// DhcpConfig configures the DHCP lease tracking feature: a background scraper
// that polls a router's DHCP server, enriches leases with switch-port and WiFi
// info, and exposes them on an authenticated, CIDR-filtered API.
type DhcpConfig struct {
	// ScrapeInterval is a Go duration (e.g. "1m") between lease scrapes. Default "1m".
	ScrapeInterval string `yaml:"scrape_interval"`
	// OfflineThreshold is a Go duration (e.g. "3m"). A device absent from the
	// lease table for longer than this is considered offline, and its next
	// reappearance starts a new continuous lease period. Default "3m".
	OfflineThreshold string `yaml:"offline_threshold"`
	// PruneAfter optionally deletes lease rows not seen for this long (Go
	// duration, e.g. "2160h"). Empty disables pruning.
	PruneAfter string `yaml:"prune_after"`

	// Router is the DHCP lease source.
	Router DhcpRouterConfig `yaml:"router"`
	// WiredSources enrich leases with switch port info (MAC -> switch/port).
	WiredSources []DhcpWiredSourceConfig `yaml:"wired_sources"`
	// WifiSources enrich leases with WiFi info (MAC -> AP/SSID/RSSI).
	WifiSources []DhcpWifiSourceConfig `yaml:"wifi_sources"`
	// Access controls which OIDC groups may see devices in which subnets.
	Access DhcpAccessConfig `yaml:"access"`
}

// DhcpRouterConfig points at the device whose DHCP server is scraped for leases.
type DhcpRouterConfig struct {
	Kind         string `yaml:"kind"`    // e.g. "mikrotik"
	Address      string `yaml:"address"` // host:port, e.g. "10.12.20.1:8728"
	Username     string `yaml:"username"`
	Password     string `yaml:"password"`
	PasswordFile string `yaml:"password_file"`
	UseTLS       bool   `yaml:"use_tls"` // dial the TLS API (port 8729 on MikroTik)
}

// DhcpWiredSourceConfig points at a switch whose MAC-to-port table is read to
// determine which physical port a wired device is connected to.
type DhcpWiredSourceConfig struct {
	Kind         string `yaml:"kind"` // e.g. "mikrotik_bridge_host"
	Name         string `yaml:"name"` // display name shown in the UI as the switch name
	Address      string `yaml:"address"`
	Username     string `yaml:"username"`
	Password     string `yaml:"password"`
	PasswordFile string `yaml:"password_file"`
	UseTLS       bool   `yaml:"use_tls"`
	// IgnoreInterfaces lists port/interface names to skip (uplink/trunk ports
	// that carry many MACs and would otherwise mislabel devices).
	IgnoreInterfaces []string `yaml:"ignore_interfaces"`
}

// DhcpWifiSourceConfig points at a wireless controller that reports which AP a
// client is associated with, plus SSID and signal strength.
type DhcpWifiSourceConfig struct {
	Kind               string `yaml:"kind"` // e.g. "unifi"
	Name               string `yaml:"name"`
	URL                string `yaml:"url"`  // e.g. "https://10.12.20.5:8443"
	Site               string `yaml:"site"` // controller site id, e.g. "default"
	Username           string `yaml:"username"`
	Password           string `yaml:"password"`
	PasswordFile       string `yaml:"password_file"`
	InsecureSkipVerify bool   `yaml:"insecure_skip_verify"` // accept self-signed TLS certs
}

// DhcpAccessConfig maps OIDC groups to the subnets (CIDRs) whose devices that
// group may see. Authenticated users whose groups match no entry see
// DefaultCidrs. The endpoint is never accessible anonymously.
type DhcpAccessConfig struct {
	// GroupCidrs maps an OIDC group name to a list of CIDRs it may view.
	GroupCidrs map[string][]string `yaml:"group_cidrs"`
	// DefaultCidrs are visible to authenticated users with no matching group.
	DefaultCidrs []string `yaml:"default_cidrs"`
}

// TabletConfig controls the wall-mounted tablet/kiosk mode.
type TabletConfig struct {
	// TrustedSubnets is a list of CIDRs. A tablet connecting from one of these
	// subnets is granted a long-lived session that may control devices.
	TrustedSubnets []string `yaml:"trusted_subnets"`
}

// PhabricatorConfig points at the Phabricator/Phorge instance whose Calendar
// is shown as room reservations on the tablet.
type PhabricatorConfig struct {
	URL          string `yaml:"url"`
	APIToken     string `yaml:"api_token"`
	APITokenFile string `yaml:"api_token_file"`
}

type BrandingConfig struct {
	PageTitle         string `yaml:"page_title" json:"page_title"`
	LogoURL           string `yaml:"logo_url" json:"logo_url"`
	LogoDarkURL       string `yaml:"logo_dark_url" json:"logo_dark_url"`
	LogoAlt           string `yaml:"logo_alt" json:"logo_alt"`
	LogoLinkURL       string `yaml:"logo_link_url" json:"logo_link_url"`
	FaviconURL        string `yaml:"favicon_url" json:"favicon_url"`
	FooterName        string `yaml:"footer_name" json:"footer_name"`
	FooterNameLinkURL string `yaml:"footer_name_link_url" json:"footer_name_link_url"`
}

type SpaceAPIConfig struct {
	Space    string                 `yaml:"space"`
	Logo     string                 `yaml:"logo"`
	Url      string                 `yaml:"url"`
	Location SpaceAPILocationConfig `yaml:"location"`
	Contact  SpaceAPIContactConfig  `yaml:"contact"`
}

type SpaceAPILocationConfig struct {
	Address  string  `yaml:"address"`
	Lat      float64 `yaml:"lat"`
	Lon      float64 `yaml:"lon"`
	Timezone string  `yaml:"timezone"`
}

type SpaceAPIContactConfig struct {
	Email    string `yaml:"email"`
	Irc      string `yaml:"irc"`
	Twitter  string `yaml:"twitter"`
	Facebook string `yaml:"facebook"`
	Phone    string `yaml:"phone"`
	Sip      string `yaml:"sip"`
	Ml       string `yaml:"ml"`
	Mastodon string `yaml:"mastodon"`
	Matrix   string `yaml:"matrix"`
	Xmpp     string `yaml:"xmpp"`
}

type DatabaseConfig struct {
	Path string `yaml:"path"` // SQLite file path
}

// LocalizedString represents a string localized into multiple languages.
// The keys are language codes (e.g. "en", "de"), and the values are the localized strings.
type LocalizedString map[string]string

type WebConfig struct {
	ListenAddress   string   `yaml:"listen_address"`
	PublicURL       string   `yaml:"public_url"`
	SpaceapiDomains []string `yaml:"spaceapi_domains"`
	// TrustedProxies is a list of IPs/CIDRs of reverse proxies (e.g. Traefik)
	// allowed to set the X-Forwarded-For header. When set, the real client IP
	// is taken from that header instead of the immediate peer.
	TrustedProxies []string `yaml:"trusted_proxies"`
}

type OidcConfig struct {
	ClientID                           string   `yaml:"client_id"`
	ClientSecret                       string   `yaml:"client_secret"`
	ClientSecretFile                   string   `yaml:"client_secret_file"`
	IssuerURL                          string   `yaml:"issuer_url"`
	ExtraScopes                        []string `yaml:"extra_scopes"`
	UsernameClaim                      string   `yaml:"username_claim"`
	MembershipExpirationTimestampClaim string   `yaml:"membership_expiration_timestamp_claim"`
	GroupsClaim                        string   `yaml:"groups_claim"`
	DebugAccessGroups                  []string `yaml:"debug_access_groups"`
}

type FrigateConfig struct {
	Url string `yaml:"url"`
}

type MQTTConfig struct {
	Broker       string `yaml:"broker"`
	Username     string `yaml:"username"`
	Password     string `yaml:"password"`
	PasswordFile string `yaml:"password_file"`
}

type EntityConfig struct {
	// ID that identifies this entity/device. Same value as .ID in VirtualDevice
	ID string `yaml:"id"`

	LocalizedName LocalizedString `yaml:"localized_name"`

	// How the device should be represented in the UI (light, fan, socket, etc.)
	Representation string `yaml:"representation"`

	// Prohibits controlling this device from the web page
	ProhibitControl bool `yaml:"prohibit_control"`

	// Negates the numeric value (value = -value)
	// Used for esphome power consumption sensors, which
	// have the CT transformer installed backwards
	NegateValue bool `yaml:"negate_value"`
}

type RoomConfig struct {
	ID                        string          `yaml:"id"`
	LocalizedName             LocalizedString `yaml:"localized_name"`
	ExcludeFromEntranceTablet bool            `yaml:"exclude_from_entrance_tablet"`

	// VoipPhoneNumber is the SIP extension/number to dial to reach this room.
	// Optional; rooms without it are not shown on the tablet phone page.
	VoipPhoneNumber string `yaml:"voip_phone_number"`

	// Color is a CSS color used for the room in charts.
	Color string `yaml:"color"`

	// PowerChartStackOrder positions the room in the power chart stack; lower is closer to the bottom.
	PowerChartStackOrder int `yaml:"power_chart_stack_order"`

	// SlugName is a short ASCII identifier used in the audio system WebSocket
	// protocol (e.g. "audytorium", "cnc").
	SlugName string `yaml:"slug_name"`

	// MapSquares defines the floor-plan tiles occupied by this room as [col, row]
	// pairs (1-indexed). Used by the Sound System page. Rooms without map squares
	// are excluded from the sound system map.
	MapSquares [][2]int `yaml:"map_squares"`

	Cameras  []string       `yaml:"cameras"`
	Entities []EntityConfig `yaml:"entities"`
}

type ExtraPowerMeterConfig struct {
	ID            string          `yaml:"id"` // vdev id of the power sensor
	LocalizedName LocalizedString `yaml:"localized_name"`
	Color         string          `yaml:"color"`

	PowerChartStackOrder int `yaml:"power_chart_stack_order"`
}

// AudioSystemConfig configures the Amdusias audio system integration.
type AudioSystemConfig struct {
	AmdusiasWsURL    string          `yaml:"amdusias_ws_url"`
	LocalizedHelpURL LocalizedString `yaml:"localized_help_url"`
}
