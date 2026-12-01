/* =============================
 * Enumerations (string literal unions)
 * ============================= */

export type EntityRepresentation =
  | "presence"
  | "camera_snapshot"
  | "temperature"
  | "humidity"
  | "light"
  | "fan"
  | "plug"
  | "socket"
  | "power"
  | "co"
  | "gas"
  | "contact"
  | "printer";

/**
 * Relay states seen in sample: "OFF" plus null.
 * Future-proof: allow "ON" too.
 */
export type RelayState = "ON" | "OFF";

export type LocalizedName = {
  [locale: string]: string;
};

export interface SnapshotImage {
  url: string;
  width: number;
  height: number;
  media_type: string;
}

export interface SnapshotState {
  images: SnapshotImage[];
  low_res_preview?: string;
}

/* =============================
 * Discriminated entity variants
 * ============================= */

/**
 * Presence (person) entity - state currently always null in sample.
 */
export interface PresenceEntity {
  representation: "presence";
  id: string;
  localized_name: LocalizedName | null;
  type: "person";
  state: number | null; // Number of people
}

/**
 * Camera snapshot entity - state carries images.
 */
export interface CameraSnapshotEntity {
  representation: "camera_snapshot";
  id: string;
  type: "camera_snapshot";
  localized_name: LocalizedName | null;
  state: SnapshotState | null;
}

/**
 * Temperature sensor - currently null state (could later hold numeric readings).
 */
export interface TemperatureEntity {
  representation: "temperature";
  id: string;
  localized_name: LocalizedName | null;
  type: "temperature";
  state: number;
}

/**
 * Humidity sensor - currently null state.
 */
export interface HumidityEntity {
  representation: "humidity";
  type: "humidity";
  id: string;
  localized_name: LocalizedName | null;
  state: number;
}

/**
 * Power usage sensor.
 */
export interface PowerEntity {
  representation: "power";
  type: "power_usage";
  id: string;
  localized_name: LocalizedName | null;
  state: number;
}

/**
 * CO sensor (ppm).
 */
export interface CoEntity {
  representation: "co";
  type: "co";
  id: string;
  localized_name: LocalizedName | null;
  state: number;
}

/**
 * Gas sensor (LEL).
 */
export interface GasEntity {
  representation: "gas";
  type: "gas";
  id: string;
  localized_name: LocalizedName | null;
  state: number;
}

/**
 * Contact sensor/window sensor.
 * State: true (closed), false (open), or null (unknown).
 */
export interface ContactEntity {
  representation: "contact";
  type: "contact";
  id: string;
  localized_name: LocalizedName | null;
  state: boolean | null;
}

/**
 * Light / Fan / Plug / Socket relay entity.
 * Some have explicit "OFF", others null (unknown / not yet fetched).
 */
export interface RelayEntity {
  representation: "light" | "fan" | "plug" | "socket";
  id: string;
  localized_name: LocalizedName | null;
  type: "relay";
  state: RelayState | null;
  prohibit_control?: boolean;
}

/** Printer state value shared by all printer vendors. */
export type PrinterStateValue =
  | "idle"
  | "printing"
  | "paused"
  | "finished"
  | "failed"
  | "offline";

/** Which vendor-specific fields a printer state carries. */
export type PrinterType = "bambu" | "anycubic";

/** One filament slot (AMS tray or external spool). */
export interface PrinterTray {
  id: number;
  type: string; // e.g. "PLA", "ABS"; "" when empty
  color: string; // RRGGBBAA hex, "" when unknown
  remain: number; // percent, -1 when unknown
  sub_brand: string;
  empty: boolean;
}

export interface PrinterAmsUnit {
  id: number;
  humidity: number; // Bambu humidity level 1-5 (lower is drier)
  temp: number;
  trays: PrinterTray[];
}

export interface PrinterLight {
  node: string;
  mode: string;
}

export interface PrinterHmsError {
  attr: number;
  code: number;
}

/** Vendor-neutral printer state (mirrors the backend PrinterBaseState struct). */
export interface PrinterBaseState {
  type: PrinterType;
  state: PrinterStateValue;
  progress: number; // percent 0-100
  remaining_time: number; // minutes
  filename: string;
  print_error: string; // vendor error code, "" when none
  print_error_text: string; // human-readable description, "" if none/unknown
  task_id: string;
  layer_num: number;
  total_layer_num: number;
  started_at: number; // unix millis, 0 if unknown
  finished_at: number; // unix millis, 0 while running
  has_thumbnail: boolean; // true once a print preview PNG has been cached
  online: boolean;
  snapshot_images?: SnapshotImage[]; // camera snapshot variants (auth-gated URLs)
  low_res_preview?: string; // tiny base64 data URL preview
  has_stream: boolean; // live stream endpoint available
}

/** Bambu Labs printer state (mirrors the backend BambuPrinterState struct). */
export interface BambuPrinterState extends PrinterBaseState {
  type: "bambu";
  error_code: string;
  nozzle_temp: number;
  nozzle_target: number;
  bed_temp: number;
  bed_target: number;
  chamber_temp: number;
  ams?: PrinterAmsUnit[];
  vt_tray?: PrinterTray;
  fan_cooling: number; // percent
  fan_aux: number; // percent
  fan_chamber: number; // percent
  wifi_signal: string; // e.g. "-74dBm"
  speed_level: number; // 1=silent 2=standard 3=sport 4=ludicrous
  nozzle_diameter: string;
  nozzle_type: string;
  lights?: PrinterLight[];
  hms?: PrinterHmsError[];
}

/** Anycubic resin printer state (mirrors the backend AnycubicPrinterState struct). */
export interface AnycubicPrinterState extends PrinterBaseState {
  type: "anycubic";
  model: string;
  firmware: string;
  serial_number: string;
  wifi_network: string; // SSID the printer is connected to
  raw_status: string; // printer's own status word (print, pause, stop, ...)
  elapsed_time: number; // minutes
  resin_volume: number; // mL needed for the whole print
  layer_height: number; // mm
  exposure_mode: string; // e.g. "UV"
}

export type PrinterState = BambuPrinterState | AnycubicPrinterState;

export interface PrinterEntity {
  representation: "printer";
  type: "printer";
  id: string;
  localized_name: LocalizedName | null;
  state: PrinterState | null;
}

/**
 * Fallback for any entity that does not cleanly fit above
 * (keeps you resilient to future additions).
 */
export interface UnknownEntity {
  id: string;
  localized_name: LocalizedName | null;
  type: string;
  representation: string;
  state: any;
}

/**
 * Union of all known entity variants.
 * UnknownEntity at end for forward compatibility.
 */
export type Entity =
  | PresenceEntity
  | CameraSnapshotEntity
  | TemperatureEntity
  | HumidityEntity
  | PowerEntity
  | CoEntity
  | GasEntity
  | ContactEntity
  | RelayEntity
  | PrinterEntity
  | UnknownEntity;

export interface RoomState {
  id: string;
  localized_name: LocalizedName;
  exclude_from_entrance_tablet: boolean;
  people_count: number;
  latest_person_detected_at: string | null;
  voip_phone_number?: string;
  entities: Entity[];
}

export type RoomStates = RoomState[];

export interface UsageHeatmapDataPoint {
  startsAt: number;
  maxPeople: number;
  manHours: number;
  activeHours: number;
}

export interface UsageHeatmapResponse {
  dataPoints: UsageHeatmapDataPoint[];
}



export interface NumericSeries {
  id: string;
  localized_name: LocalizedName | null;
  color?: string;
  values: (number | null)[];
}

export interface PowerStatsResponse {
  timestamps: number[];
  series: NumericSeries[];
}

export type ProblemKind =
  | "LostContactBatteryPoweredZigbeeDevice"
  | "LostContactMainsPoweredZigbeeDevice"
  | "LostContactPowerMeter";

/** Item of GET /api/v1/problems */
export interface Problem {
  kind: ProblemKind;
  vdev_name: string;
  room_id: string | null;
  room_localized_name: LocalizedName | null;
  /** RFC 3339 */
  last_seen_at: string;
}
