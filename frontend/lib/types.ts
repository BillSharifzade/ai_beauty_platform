// A shop code. Shops live in the database and are connected through the admin
// panel, so this cannot be a closed union of known names.
export type Source = string;

export type Role = "user" | "assistant";

export type UserRole = "customer" | "admin" | "superadmin";

export interface User {
  id: number;
  phone: string;
  name?: string;
  role: UserRole;
  created_at: string;
}

export interface AuthResponse {
  user: User;
  token: string;
  expires_at: string;
}

/**
 * Where a chat stands in the agreement protocol.
 *
 * A list is agreed to twice: once as positions ("clarifying" -> "proposed"),
 * once as a basket of real products ("cart" -> "locked"). The last step is
 * final — a locked chat takes no more messages and nothing in it can change.
 */
export type SessionStage = "clarifying" | "proposed" | "cart" | "locked";

export interface SessionSummary {
  id: number;
  title: string;
  stage: SessionStage;
  message_count: number;
  has_confirmed_cart: boolean;
  created_at: string;
  updated_at: string;
}

/** One line of a list the buyer is asked to approve. */
export interface PlanItem {
  query: string;
  qty?: number;
  unit?: string;
  /** The task survives without it: a pilaf without barberries is still pilaf. */
  optional?: boolean;

  /** The product this position already resolved to — «Dermavia парфюмерная
   *  вода цитрусовые, 50 мл» — which is what approval would actually buy.
   *  Absent when no shop could answer the position, and then the query is all
   *  there is to show. */
  picked?: string;
  product_id?: number;
  image_url?: string;
  /** The picked product's price, so the card says what the sentence says. */
  price?: number;
  /** Why this product and not the next one, in the assistant's words —
   *  «матирует, салициловая кислота под поры». Only on care positions. */
  reason?: string;
}

export interface PlanView {
  goal?: string;
  items: PlanItem[];
}

export interface ChatMessage {
  id: number;
  role: Role;
  content: string;
  cart_id?: number;

  /** The list this message displayed, frozen as it was shown. Only the newest
   *  one is still approvable. */
  plan?: PlanView;

  created_at: string;
}

export interface SessionDetail {
  session: SessionSummary;
  messages: ChatMessage[];
  cart?: Cart;
}

/** Whether a position is required for the task or merely an improvement. */
export type ItemRole = "core" | "optional";

export type MissingReason =
  | "excluded"
  | "not_found"
  | "out_of_stock"
  | "nothing_selected";

export interface CartOption {
  product_id: number;
  id: string;
  name: string;
  price: string;
  stock: number;
  is_rx?: boolean;
  chosen: boolean;
  qty?: number;
  line_total?: string;
  issue?: string;

  /* What the card draws around the name. All optional, and absent for most
     products today — the card is laid out to look finished without them. */
  image_url?: string;
  image_alt?: string;
  brand?: string;
  /** Shops of the chain that hold it right now, short names. */
  stores?: string[];
  volume_ml?: string;
  spf?: number;
  actives?: CardActive[];

  /* An expiry discount. `price` above is already the discounted one, so totals
     need no help; these three are what lets the card show the old price and
     say why it is not the price any more. */
  old_price?: string;
  discount_pct?: number;
  discount_reason?: string;
}

export interface CardActive {
  name: string;
  /* Omitted when the label did not state a strength; never sent as zero. */
  percent?: string;
}

export interface CartItem {
  id: number;
  query: string;
  source: Source;
  source_name: string;
  role: ItemRole;
  excluded: boolean;
  requested_qty?: string;
  requested_unit?: string;

  /** How the packs in the basket add up against the request: "2 × 500 г = 1 кг". */
  coverage?: string;

  /** False when the pack size could not be read and the amount needs checking. */
  coverage_verified: boolean;

  options: CartOption[];
  total: string;
  issue?: string;

  /** Why the position sits in another shop than the list was built for. */
  note?: string;
}

export interface Alternative {
  source: Source;
  source_name: string;
  product_id: number;
  name: string;
  price: string;
  stock: number;

  old_price?: string;
  discount_pct?: number;
  discount_reason?: string;
}

export interface MissingItem {
  item_id: number;
  query: string;
  reason: MissingReason;
  alternatives: Alternative[];
}

/** One task the buyer asked for, with its own completeness. */
export interface CartGoal {
  id: number;
  goal: string;
  items: CartItem[];
  missing: MissingItem[];
  complete: boolean;

  /** Wanted-but-not-required positions that will not be bought. */
  optional_missing: number;

  /** Positions in the basket whose amount could not be reconciled. */
  needs_check: number;

  core_total: number;
  core_ready: number;
  total: string;
  item_count: number;
}

export interface CartShopTotal {
  source: Source;
  source_name: string;
  item_count: number;
  total: string;
}

export interface CartUnavailable {
  item_id: number;
  query: string;
  reason: string;
  product_id?: number;
  name?: string;
  qty?: number;
  note: string;
}

export interface Cart {
  id: number;
  status: "draft" | "confirmed";
  goals: CartGoal[];
  shops: CartShopTotal[];
  unavailable: CartUnavailable[];
  total: string;
  item_count: number;
  confirmed_at?: string;
  /** Refresh points spent on this basket, what they took off, what is left. */
  points_redeemed: number;
  discount: string;
  to_pay: string;
  /** Points the confirmed basket earned back. */
  points_earned: number;
}

/**
 * A question with the buyer's own ready answers under it.
 *
 * Two things ask. The planner holds a list back until it knows one more thing,
 * and sends its question here. The consultation asks in the middle of an
 * answer, and sends only the options: the question is already in `reply`, in
 * its own words, so `question` is empty and the chips are drawn on their own.
 */
export interface Refinement {
  question: string;
  options: string[];
}

export interface SendMessageResponse {
  /** "plan" is a list waiting to be approved; "nothing" is a turn the
   *  assistant could not turn into a list at all, carrying a reply and no
   *  cart. A basket ("result") now only ever arrives from approving. */
  type: "question" | "plan" | "result" | "nothing";
  stage: SessionStage;

  /** The message the list belongs to. Approval addresses it by id so that a
   *  basket can only be built from the list that was actually on screen. */
  message_id?: number;
  plan?: PlanView;

  /** How many more questions this task may be asked. */
  questions_left?: number;

  reply?: string;
  cart?: Cart;
  added?: number;
  origin?: string;
  source?: Source;
  refinement?: Refinement;
  disclaimer?: string;
}

export interface ConfirmCartResponse {
  cart: Cart;
  stage: SessionStage;
}

export interface SpinoffResponse {
  session: SessionSummary;
}

export interface ApiError {
  error: string;
  code: string;
  fields?: Record<string, string>;
}

/* ---- Admin -------------------------------------------------------------- */

export type SourceStatus = "draft" | "live" | "disabled";

export type ConnectionKind = "postgres" | "api" | "csv";

export interface ColumnMapping {
  ext_id: string;
  name: string;
  price?: string;
  stock?: string;
  is_rx?: string;
}

export interface ConnectionView {
  kind: ConnectionKind;
  table?: string;
  url?: string;
  items_path?: string;
  mapping: ColumnMapping;
  secret_mask?: string;
  has_secret: boolean;
  interval_seconds: number;
}

export interface SyncState {
  last_run_at?: string;
  last_ok_at?: string;
  last_error?: string;
  seen: number;
  inserted: number;
  updated: number;
  deleted: number;
}

export interface SyncRun {
  status: "ok" | "unchanged" | "failed" | "blocked";
  seen: number;
  inserted: number;
  updated: number;
  deleted: number;
  took?: string;
  error?: string;
  started_at?: string;
  finished_at?: string;
}

export interface SourceView {
  id: number;
  code: string;
  name: string;
  category: string;
  description: string;
  disclaimer?: string;
  exclude_rx: boolean;
  status: SourceStatus;
  owner_id?: number;
  products: number;
  tagged: number;
  retired: number;
  connection?: ConnectionView;
  sync?: SyncState;
}

export interface InspectResponse {
  columns: string[];
  mapping: ColumnMapping;
  sample: Record<string, string>[];
  note?: string;
}

export interface ConceptSuggestion {
  name: string;
  description: string;
  aliases: string[];
  patterns: string[];
}

export interface SuggestConceptsResponse {
  concepts: ConceptSuggestion[];
  note?: string;
}

export interface TagRun {
  rounds: number;
  concepts: number;
  tagged: number;
  untagged: number;
  total: number;
  took: string;
  note?: string;
}

export interface CatalogueProduct {
  id: number;
  source: Source;
  ext_id: string;
  name: string;
  price: string;
  stock: number;
  is_rx?: boolean;
  tags: string[];
  retired?: boolean;
  image_url?: string;
  brand?: string;
  product_type?: string;

  /**
   * The label, as somebody typed it off the box.
   *
   * Absent — not empty — when nobody has: the server omits the field rather
   * than sending "", and the screen reads that absence as the gap it is there
   * to show. Everything else on this row comes from the shop's own system;
   * this is the only column a person owns.
   */
  ingredients?: string;
  /** How long it lasts and keeps: the shop\'s numbers and the effective ones. */
  lifecycle?: ProductLifecycleInfo;
}

export interface CatalogueResponse {
  products: CatalogueProduct[];
  total: number;
  limit: number;
  offset: number;
}

/**
 * One product, resolved from an id.
 *
 * What a shelf QR code turns into. Thin on purpose: the chat needs a name to
 * ask about the thing the buyer is holding, and everything else about it is
 * answered better by asking than by another field here.
 */
export interface ProductBrief {
  id: number;
  name: string;
  name_tg?: string;
  brand?: string;
  product_type?: string;
  price: number;
  available: number;
}

export interface UserGrant {
  source_id: number;
  source_code: string;
  source_name: string;
  level: string;
}

export interface AdminUser {
  id: number;
  phone: string;
  name?: string;
  role: UserRole;
  created_at: string;
  grants: UserGrant[];
}

/* ---- Setup and preprocessing ---- */

export interface SetupStatus {
  schema_version: number;
  tenant: string;
  currency: string;
  products: number;
  in_stock: number;
  structured: number;
  embedded: number;
  translated: number;
  with_images: number;
  sources_live: number;
  sources_draft: number;
  sources_disabled: number;
  receipts: number;
  receipts_from?: string;
  receipts_to?: string;
  forecasts: number;
  forecast_at?: string;
  markdowns: number;
  repeat_pairs: number;
  repeat_at?: string;
  orders: number;
  orders_sent: number;
  digests: number;
  digest_at?: string;
  users: number;
  admins: number;
  push_configured: boolean;
  push_subscriptions: number;
  llm_configured: boolean;
  llm_model: string;
  seeded: boolean;
}

/**
 * A pass of the structural reading the worker does over a catalogue.
 *
 * `read` is what this pass wrote. The rest describe the shop afterwards, which
 * is what an admin actually wants to know: a pass that read forty products is
 * only interesting next to the four thousand already done.
 */
export interface EnrichRun {
  rounds: number;
  pending: number;
  read: number;
  live: number;
  enriched: number;
  typed: number;
  embedded: number;
  types: number;
  took: string;
  note?: string;
}


/* ---- Analytics ---------------------------------------------------------
 *
 * What the autopilot did and why. These mirror internal/http/handler/analytics.go
 * field for field; the shapes are deliberately flat, because every one of them
 * is read straight into a table or a tile.
 */

export type AutopilotMode = "shadow" | "live" | "paused";

export interface Overview {
  tenant: string;
  currency: string;
  mode: AutopilotMode;
  mode_text: string;
  budget: {
    month: string;
    total: number;
    committed: number;
    remaining: number;
    pct_used: number;
  };
  catalogue: {
    products: number;
    below_reorder: number;
    out_of_stock: number;
    no_supplier: number;
  };
  orders: {
    shadow: number;
    held: number;
    approved: number;
    sent: number;
    value: number;
    profit: number;
  };
  expiring: { positions: number; units: number; value: number };
  forecast: { products: number; intermittent: number; computed_at?: string };
}

export interface OrderRow {
  id: number;
  supplier: string;
  status: string;
  status_text: string;
  held_reason?: string;
  lines: number;
  total: number;
  profit: number;
  created_at: string;
  sent_at?: string;
}

export interface OrderLine {
  product: string;
  method_text?: string;
  brand?: string;
  qty: number;
  unit_cost: number;
  retail: number;
  line_total: number;
  reason: Record<string, unknown>;
}

export interface OrderDetail {
  order: OrderRow;
  supplier: { lead_time_days: number; reliability: number };
  lines: OrderLine[];
}

export interface ExpiringRow {
  product: string;
  shop?: string;
  qty: number;
  expires_on: string;
  days_left: number;
  value: number;
  forecast_21d: number;
  will_sell: number;
}

export interface ForecastRow {
  product: string;
  brand?: string;
  type?: string;
  method: string;
  method_text: string;
  mean_21d: number;
  p90_21d: number;
  seasonal_factor: number;
  history_days: number;
  available: number;
  reorder_point: number;
  order_up_to: number;
}

export interface DigestIdea {
  kind: string;
  title: string;
  detail: string;
  impact?: number;
}

export interface Digest {
  date: string;
  narrative: string;
  facts: Record<string, any>;
  ideas: DigestIdea[];
  built_now?: boolean;
}

/** A span of days, with the flows added up and the levels read off the end. */
export interface DigestRange {
  from: string;
  to: string;
  days: Digest[];
  summary: {
    currency?: string;
    days_in_span: number;
    /* Days in the span with no report at all. A total over 11 of 30 days is a
       different number from a total over 30, so the page has to say which. */
    days_missing: number;
    orders: {
      total: number;
      count: number;
      lines: number;
      expected_profit: number;
      by_supplier: { name: string; total: number; lines: number }[];
    };
    held: { rule: string; human?: string; count: number }[];
    /* Levels, as of the most recent day covered — never summed. */
    budget?: Record<string, any>;
    expiring?: any[];
    level_as_of?: string;
  };
}

export interface DecisionRow {
  at: string;
  kind: string;
  actor: string;
  rule?: string;
  summary: string;
}


/* ---- Распознавание по фото --------------------------------------------- */

export interface VisionActive {
  name: string;
  percent: number;
}

export interface VisionItem {
  raw_label: string;
  brand: string;
  product_type: string;
  texture: string;
  volume_ml: number;
  spf: number;
  shade: string;
  confidence: number;
  uncertainty: string;
  actives: VisionActive[];
}

export interface VisionCandidate {
  product_id: number;
  name: string;
  brand: string;
  type: string;
  price: number;
  volume_ml: number;
  available: number;
  /** Why this one is being offered — written by the matcher, not a model. */
  why: string;
}

export interface VisionMatch {
  item: VisionItem;
  exact?: VisionCandidate[];
  analogues?: VisionCandidate[];
  notice?: string;
  notice_code?: string;
}

export interface VisionResult {
  kind: string;
  notes?: string;
  matches: VisionMatch[];
  /** A refusal about the whole picture rather than one item — today a selfie. */
  notice?: string;
  notice_code?: string;
}

/* ---- Repeat purchases ---- */

/**
 * One product the buyer's own receipts say is about due.
 *
 * Every field is a fact from the shop's data rather than a model's opinion,
 * and they travel together so the reminder on screen can be checked: when it
 * was last bought, how often it usually is, and how many purchases that
 * "usually" rests on.
 */
export interface RepeatNudge {
  product_id: number;
  product: string;
  brand?: string;
  price: number;
  in_stock: number;
  last_bought: string;
  days_since: number;
  interval_days: number;
  purchases: number;
  expected_on: string;
  days_overdue: number;
  confidence: number;
}

/**
 * The answer to "has the assistant anything to say first".
 *
 * `delivered: false` is the normal answer — at most one such message a day,
 * and only when something is actually due — so the client treats it as
 * routine, not as a failure.
 */
export interface NudgeResponse {
  delivered: boolean;
  session_id?: number;
  message?: string;
  items: RepeatNudge[];
}

export interface RetentionRow {
  customer_ref: string;
  product: string;
  last_bought: string;
  interval_days: number;
  purchases: number;
  expected_on: string;
  days_overdue: number;
  confidence: number;
}

export interface Retention {
  due_this_week: number;
  overdue: number;
  at_risk_customers: number;
  confident: number;
  total: number;
  computed_at?: string;
  rows: RetentionRow[];
}

/* ---- Markdowns ----------------------------------------------------------
   The expiry-discount agent, mirroring internal/http/handler/markdowns.go.
   Its mode is not a status field: 'shadow' means the rows below exist only on
   this screen, 'active' means a buyer is being quoted them. */

export type MarkdownMode = "off" | "shadow" | "active";

export interface MarkdownTotals {
  positions: number;
  units: number;
  discount_value: number;
  value_covered: number;

  /** Everything the predicate flags today, decided or not. The gap against
      value_covered is what the envelope left on the shelf. */
  at_risk_positions: number;
  at_risk_units: number;
  at_risk_value: number;

  budget: number;
  budget_used: number;
  budget_pct: number;

  braked: boolean;
}

export interface MarkdownRow {
  id: number;
  product: string;
  brand?: string;
  shop?: string;
  expires_on: string;
  days_left: number;
  on_hand: number;
  expected_sales: number;
  surplus: number;
  value_at_risk: number;
  discount_pct: number;
  price: number;
  price_new: number;
  status: string;
  status_text: string;
  /** The sentence the buyer is shown. Always names the expiry as the cause. */
  reason: string;
}

export interface Markdowns {
  mode: MarkdownMode;
  mode_text: string;
  max_pct: number;
  currency: string;
  totals: MarkdownTotals;
  rows: MarkdownRow[];
}

export interface MarkdownModeChange {
  mode: MarkdownMode;
  mode_text: string;
  from: string;
  affected: number;
}

/* ---- Demand -------------------------------------------------------------
   What the shop was asked for and did not have, mirroring
   internal/http/handler/demand.go. Note what `hits` is and is not: it counts
   every time this thing has ever been asked for, while the period filter only
   decides which rows are shown. A row under "7 дней" is one somebody asked for
   this week; its number is still the lifetime total, and the screen says so
   rather than quietly implying otherwise. */

export interface DemandRow {
  /** The normalised thing that was asked for — the grouping key, and what a
      purchaser would type into a supplier's catalogue. */
  term: string;
  shop?: string;

  hits: number;
  first_seen_at: string;
  last_seen_at: string;

  /** Up to three of the sentences that produced this row, freshest first.
      They carry what the structured fields cannot: a fragrance, a budget, a
      brand somebody named. */
  examples: string[];

  /** The wishes the planner did resolve: skin type, domain. */
  attributes: string[];
}

export interface Demand {
  /** The window the rows were filtered by; 0 means every request ever seen. */
  days: number;
  rows: DemandRow[];
}

/* ---- Series for charts --------------------------------------------------
   GET /analytics/series?days=. Mirrors internal/http/handler/analytics_series.go.
   Arrays are ascending by date with day gaps filled with zeros; week keys are
   the Monday. */

export interface SalesDay {
  date: string;
  revenue: number;
  units: number;
  receipts: number;
}

export interface WeekRow {
  week: string;
  actual_units: number;
  actual_revenue: number;
  forecast_units: number;
}

export interface ForecastWeek {
  week: string;
  forecast_units: number;
  p90_units: number;
}

export interface Series {
  currency: string;
  days: number;
  from: string;
  to: string;
  sales: SalesDay[];
  sales_prev_total: { revenue: number; units: number; receipts: number };
  weekly: WeekRow[];
  forecast_weeks: ForecastWeek[];
  orders_by_day: { date: string; count: number; total: number }[];
  orders_by_status: { status: string; status_text: string; count: number; total: number }[];
  stock_health: { products: number; in_stock: number; low: number; out: number; no_supplier: number };
  expiring_by_week: { week: string; units: number; value: number; batches: number }[];
  by_shop: { shop: string; revenue: number; units: number }[];
  top_brands: { name: string; revenue: number; units: number }[];
  top_types: { name: string; revenue: number; units: number }[];
  budget_burn: { date: string; committed: number }[];
  budget_total?: number;
  retention: {
    due_week: number;
    overdue: number;
    upcoming: number;
    buckets: { label: string; count: number }[];
  };
  demand_by_week: { week: string; requests: number; terms: number }[];
  markdowns?: { active?: number; shadow?: number; discount_value?: number };
}

/* ---- Дневник кожи -------------------------------------------------------
   Mirrors internal/skin/diary.go. Everything here is what the person said
   about their own skin and arithmetic over it — never a name for a condition. */

/** Codes the shop files skin types under (skin_types table). */
export type SkinType = "combination" | "dry" | "normal" | "oily" | "sensitive";

/** Codes the shop files concerns under (skin_concerns table). */
export type SkinConcern =
  | "acne"
  | "aging"
  | "barrier"
  | "dehydration"
  | "dullness"
  | "pigmentation"
  | "pores"
  | "redness";

export interface SkinProfile {
  user_id: number;
  skin_type?: string;
  concerns: string[];
  /** Ingredients to leave out, by INCI. Binding, not a preference. */
  avoid_inci: string[];
  budget?: number;
  /** The cycle, opt-in only. */
  cycle_opt_in?: boolean;
  cycle_length?: number;
  cycle_last_on?: string;
}

/** One day, as reported. Each axis is 1–5; an absent axis was not answered. */
export interface SkinEntry {
  date: string;
  hydration?: number;
  oiliness?: number;
  irritation?: number;
  breakouts?: number;
  overall?: number;
  context?: Record<string, unknown>;
  note?: string;
}

export interface SkinTrend {
  axis: string;
  recent: number;
  previous: number;
  delta: number;
  recent_n: number;
  previous_n: number;
  /** False when either window is too thin or the shift is inside the noise. */
  meaningful: boolean;
  direction: string;
}

/** How one step is done: how much, how, and the wait before the next. */
export interface StepGuide {
  amount: string;
  how: string;
  wait_seconds: number;
  dose_ml: number;
  tip?: string;
}

export interface RoutineStep {
  step_no: number;
  kind: string;
  product_id?: number;
  name?: string;
  price?: number;
  days_of_week: number[];
  note?: string;
  when?: string;
  frequency?: string;
  brand?: string;
  image_url?: string;
  product_type?: string;
  volume_ml?: number;
  guide?: StepGuide;
  /** Days the jar lasts at this step's dose and rhythm; 0 when unknown. */
  days_supply?: number;
  /** The shop's own guide for the product, when written. */
  product_guide?: ProductGuide;
}

export type RoutineTime = "morning" | "evening" | "makeup";

/* ---- Tracker ---- */

export interface Check {
  day: string;
  time_of_day: RoutineTime;
  step_no: number;
  done: boolean;
  note?: string;
}

export interface StreakDay {
  day: string;
  morning: number;
  morning_total: number;
  evening: number;
  evening_total: number;
  complete: boolean;
}

export interface Streak {
  days: StreakDay[];
  current: number;
  best: number;
  today: string;
}

export interface CompatProduct {
  id: number;
  name: string;
  brand?: string;
  image_url?: string;
  actives: string[];
  /** Whether the shop has any composition for it at all. */
  known: boolean;
}

export interface CompatOption {
  id: number;
  name: string;
  brand?: string;
  image_url?: string;
  price: number;
  actives: string[];
  why: string;
}

export interface CompatAlternative {
  instead_of_id: number;
  instead_of: string;
  keep: string[];
  options: CompatOption[];
  note?: string;
}

export interface Conflict {
  a: string;
  b: string;
  products_a: string[];
  products_b: string[];
  text: string;
}

export interface CompatResult {
  products: CompatProduct[];
  conflicts: Conflict[];
  unresolved: string[];
  unknown: string[];
  alternatives: CompatAlternative[];
  verdict: string;
}

export interface ProductHit {
  id: number;
  name: string;
  brand?: string;
  image_url?: string;
  product_type?: string;
  price: number;
  in_stock: boolean;
}

export interface Weather {
  place: string;
  temp_c: number;
  humidity: number;
  uv_index: number;
  uv_max: number;
  code: number;
  text: string;
  fetched_at: string;
  /** WHO level of the day's peak and what it means for skin. */
  uv_level?: "low" | "moderate" | "high" | "very_high" | "extreme" | string;
  uv_advice?: string;
  /** Hours with UV ≥ 3 today, «11:00–17:00». */
  uv_hours?: string;
  stale?: boolean;
  source?: string;
}

export interface Tip {
  kind: string;
  text: string;
}

/** One thing that happened, as the person may record it (lib/dayFlags.ts). */
export interface DayFlag {
  key: string;
  label: string;
}

/** Advice on one step of today's routine, by step kind («актив», «увлажнение»). */
export interface StepNote {
  kind: string;
  text: string;
  /** The step is better left out today. The tick stays enabled. */
  skip: boolean;
}

/** Today's and yesterday's flags and what they mean for the routine. */
export interface Rhythm {
  today: string[];
  yesterday: string[];
  tips: Tip[];
  step_notes: StepNote[];
}

export interface SkinContext {
  weather: Weather | null;
  /** Weather and season first, then the day's own flags. */
  tips: Tip[];
  now: string;
  /** The shop's date, which is the one the flags are written on. */
  today?: string;
  rhythm?: Rhythm;
  flags?: DayFlag[];
  season?: Season;
  cycle?: CyclePhase | null;
}

export interface ReminderSettings {
  enabled: boolean;
  tz: string;
  morning_at: string;
  evening_at: string;
  spf_enabled: boolean;
  spf_every_min: number;
  spf_from: string;
  spf_to: string;
  push_configured: boolean;
  push_subscribed: boolean;
}

export interface Routine {
  id?: number;
  time_of_day: RoutineTime;
  steps: RoutineStep[];
  total: number;
  started_on?: string;
  rationale?: string;
  notices?: string[];
}

/* ---- Refresh (the take-back programme) -------------------------------------------------------
   Mirrors internal/refresh. Empty containers back to the shop, bonuses back
   to the buyer; the balance is the ledger's sum and nothing else. */

export interface RefreshMaterial {
  code: string;
  label: string;
  points: number;
  accepted: boolean;
  how: string;
}

export interface RefreshRules {
  point_value: number;
  max_redeem_share: number;
  purchase_accrual_share: number;
  max_items: number;
  max_qty: number;
  max_open: number;
  materials: RefreshMaterial[];
}

export type RefreshStatus = "pending" | "accepted" | "rejected" | "cancelled";

export interface RefreshItem {
  id: number;
  product_id?: number;
  product_name: string;
  brand?: string;
  image_url?: string;
  material: string;
  qty: number;
  points: number;
}

export interface RefreshCustomer {
  user_id: number;
  phone: string;
  name: string;
}

export interface RefreshReturn {
  id: number;
  code: string;
  status: RefreshStatus;
  source?: number;
  source_name?: string;
  points_expected: number;
  points: number;
  note: string;
  staff_note: string;
  created_at: string;
  decided_at?: string;
  items: RefreshItem[];
  /** Only on the counter's side. */
  customer?: RefreshCustomer;
}

export interface RefreshMonth {
  month: string;
  containers: number;
  points: number;
}

export interface RefreshSuggestion {
  product_id: number;
  name: string;
  brand?: string;
  image_url?: string;
  product_type?: string;
  volume_ml?: number;
  origin: string;
}

export interface RefreshSummary {
  balance: number;
  pending_points: number;
  containers: number;
  earned: number;
  earned_refresh: number;
  earned_buying: number;
  redeemed: number;
  rules: RefreshRules;
  returns: RefreshReturn[];
  months: RefreshMonth[];
  suggestions: RefreshSuggestion[];
}

export interface RefreshItemInput {
  product_id?: number;
  material: string;
  qty: number;
}

export interface RefreshDecision {
  accept: boolean;
  source?: number;
  staff_note?: string;
  items?: { id: number; material: string; qty: number }[];
}

export interface RefreshStats {
  pending: number;
  containers: number;
  containers_month: number;
  containers_prev_month: number;
  points_issued: number;
  points_redeemed: number;
  participants: number;
  weeks: { week: string; containers: number }[];
  materials: { material: string; label: string; containers: number }[];
  top: { label: string; containers: number; points: number }[];
  stores: { id: number; name: string }[];
  rules: RefreshRules;
  recent: RefreshReturn[];
}

/* ---- Онлайн-канал --------------------------------------------------------
   The shop's own order log and monthly ABC, loaded by cmd/realsales. The one
   set of numbers in the admin that the simulator did not produce. */

export interface OnlineHeadline {
  orders: number;
  sum: number;
  delivered: number;
  delivered_sum: number;
  cancelled: number;
  cancelled_sum: number;
  open: number;
  cancel_rate: number;
  customers: number;
  repeaters: number;
  avg_order: number;
  median_order: number;
  points_orders: number;
  points_total: number;
  points_users: number;
  top_tenth_share: number;
  delivery_orders: number;
  pickup_orders: number;
}

export interface OnlineSKU {
  name: string;
  brand: string;
  units: number;
  revenue: number;
  orders: number;
  ext_id?: string;
  product_id?: number;
  image_url?: string;
  class: string;
}

export interface OnlineABC {
  skus: number;
  units: number;
  revenue: number;
  lines: number;
  matched: number;
  singletons: number;
  a: number;
  b: number;
  c: number;
  top: OnlineSKU[];
  brands: { brand: string; revenue: number; units: number; skus: number }[];
}

export interface OnlineChannel {
  months: string[];
  month: string;
  currency: string;
  head: OnlineHeadline;
  prev?: OnlineHeadline;
  prev_month?: string;
  by_method: { method: string; orders: number; sum: number; avg: number; cancelled: number; cancel_rate: number }[];
  by_pickup: { point: string; source_code?: string; orders: number; cancelled: number; cancel_rate: number }[];
  by_status: { status: string; outcome: string; orders: number; sum: number }[];
  by_hour: number[];
  by_weekday: number[];
  by_day: { date: string; orders: number; sum: number; cancelled: number; delivered_sum: number }[];
  repeat: { bucket: string; customers: number; sum: number }[];
  abc?: OnlineABC | null;
  loaded_at?: string;
}

/** One chip under an empty chat: what people ask, or what this person's own data suggests. */
export interface Suggestion {
  text: string;
  kind: "popular" | "personal" | "default";
}

export interface PromptStat {
  text: string;
  hits: number;
}

export interface PromptMiss {
  prompt: string;
  hits: number;
  first_seen_at?: string;
  last_seen_at?: string;
}

/** A product a person bought that is about to run out or has gone off. */
export interface LifecycleDue {
  id: number;
  product_id: number;
  ext_id: string;
  name: string;
  brand?: string;
  image_url?: string;
  price: number;
  in_stock: boolean;
  bought_at: string;
  ends_on: string;
  expires_on: string;
  status: "ending" | "expired" | string;
  basis: "personal" | "product" | "step" | "default" | string;
  usage_days: number;
  days_left: number;
  step?: string;
  step_ru?: string;
  summary?: string;
}

export interface LifecycleAnswer {
  answer: "ended" | "still" | "never";
  session_id?: number;
  cart_id?: number;
  item_id?: number;
  product?: string;
  message: string;
}

export interface Notification {
  id: number;
  kind: string;
  title: string;
  body: string;
  payload: Record<string, unknown>;
  created_at: string;
  read_at?: string;
  acted_at?: string;
}

export interface LifecycleDefault {
  step: string;
  step_ru?: string;
  usage_days: number;
  shelf_life_days: number;
}

export interface ProductLifecycleInfo {
  usage_days?: number;
  shelf_life_days?: number;
  effective_usage: number;
  effective_shelf: number;
  step?: string;
  step_ru?: string;
}

export interface ClientCard {
  lang?: "ru" | "tg";
  family?: string[];
  skin_type?: string;
  concerns?: string[];
  avoid?: string[];
  budget?: number;
  routine?: string[];
  brands?: string[];
  recent_purchases?: string[];
  buys?: string[];
  running_out?: string[];
  notes?: string[];
  purchases: number;
  chats: number;
  memory_enabled: boolean;
  since?: string;
  streak?: number;
}

export interface ClientNote {
  id: number;
  note: string;
  source: string;
  created_at: string;
}

export interface ClientPurchase {
  name: string;
  brand?: string;
  price: number;
  qty: number;
  sold_at: string;
  product_id: number;
}

export interface ClientSession {
  id: number;
  title: string;
  stage: string;
  updated_at: string;
  messages: number;
}

export interface Client360 {
  user_id: number;
  name?: string;
  phone: string;
  customer_ref?: string;
  role: string;
  created_at: string;
  card: ClientCard;
  card_text: string;
  notes: ClientNote[];
  purchases: ClientPurchase[];
  sessions: ClientSession[];
  lifecycle: LifecycleDue[];
  points: number;
  checks_30d: number;
  events_30d: number;
}

export interface SlowRow {
  product_id: number;
  name: string;
  brand?: string;
  kind?: string;
  domain?: string;
  stock: number;
  price: number;
  silent_days: number;
  discount_pct: number;
  status: string;
  held?: string;
}

export interface SlowMovers {
  mode: "off" | "shadow" | "active" | string;
  days: number;
  rows: SlowRow[];
}

export interface Recommendation {
  product_id: number;
  ext_id: string;
  name: string;
  brand?: string;
  price: number;
  image_url?: string;
  step?: string;
  step_ru?: string;
  summary?: string;
  kind: "completes" | "brand" | "together" | string;
  reason: string;
}

export interface GuideStep {
  title: string;
  text: string;
}

export interface GuideMedia {
  file_id?: string;
  kind: "image" | "video" | "pdf" | string;
  url: string;
  caption?: string;
}

export interface ProductGuide {
  ext_id?: string;
  title: string;
  body: string;
  steps: GuideStep[];
  media: GuideMedia[];
  updated_at?: string;
  generic?: boolean;
}

export interface AxisProgress {
  axis: string;
  label: string;
  before: number;
  after: number;
  before_n: number;
  after_n: number;
  delta: number;
  direction: "improved" | "worsened" | "same" | "unknown" | string;
  lower_is_better: boolean;
}

export interface Progress {
  since?: string;
  since_what?: string;
  days: number;
  axes: AxisProgress[];
  entries: number;
  adherence: number;
  checks: number;
  check_slots: number;
  streak: number;
  products_in_routine: number;
  products_finished: number;
  enough_data: boolean;
}

export interface RoutineDraftStep {
  kind: string;
  product_id?: number;
  days_of_week: number[];
  note?: string;
  /** For the editor's own display only. */
  name?: string;
  price?: number;
  image_url?: string;
}

/* ---- 2026-09-10: the roadmap's ideas -------------------------------------- */

export interface SkinPhoto {
  id: number;
  taken_on: string;
  label: "checkin" | "before" | "after";
  file_id: string;
  note?: string;
  url: string;
}

export interface Correlation {
  flag: string;
  label: string;
  axis: string;
  axis_ru: string;
  with: number;
  without: number;
  delta: number;
  n_with: number;
  n_without: number;
  honest: string;
}

export interface CheaperOption {
  product_id: number;
  name: string;
  price: number;
  monthly: number;
  shared_actives: string[];
  note: string;
}

export interface CostStep {
  step_no: number;
  kind: string;
  time_of_day: RoutineTime;
  product_id: number;
  name: string;
  price: number;
  days_supply: number;
  monthly: number;
  assumed: boolean;
  cheaper?: CheaperOption;
}

export interface RoutineCost {
  steps: CostStep[];
  monthly: number;
  possible_saving: number;
}

export interface GlossaryItem {
  inci: string;
  name: string;
  why: string;
  how?: string;
  conflicts?: string[];
  strong: boolean;
  in: string[];
}

export interface TimelineItem {
  id: number;
  product_id: number;
  name: string;
  brand?: string;
  image_url?: string;
  bought_at: string;
  ends_on: string;
  expires_on: string;
  days_left: number;
  status: string;
  basis: string;
  step?: string;
}

export interface Challenge {
  id: number;
  title: string;
  text: string;
  rule: "streak" | "entries" | "checks";
  target: number;
  points: number;
  starts_on: string;
  ends_on: string;
  joined: boolean;
  progress: number;
  completed: boolean;
  awarded: boolean;
}

export interface FamilyMember {
  id: number;
  name: string;
  relation: string;
  age_group: string;
  skin_type: string;
  concerns: string[];
  avoid_inci: string[];
  note: string;
}

export interface PriceAlert {
  id: number;
  product_id: number;
  name: string;
  image_url?: string;
  price_at: number;
  price_now: number;
  created_at: string;
  fired_at?: string;
}

export interface Season {
  key: "winter" | "summer" | "mid";
  title: string;
  why: string;
}

export interface CyclePhase {
  phase: string;
  phase_ru: string;
  day: number;
  tip: string;
}

/* Admin: the boards. */
export interface DeadStockRow {
  product_id: number;
  name: string;
  brand?: string;
  kind?: string;
  stock: number;
  price: number;
  unit_cost: number;
  silent_days: number;
  discount_pct: number;
  kind_rate_per_day: number;
  expected_sold_30d: number;
  recovered: number;
  at_risk: number;
}
export interface DeadStock {
  mode: string;
  rows: DeadStockRow[];
  positions: number;
  units: number;
  value_at_cost: number;
  value_at_price: number;
  recovered_if_on: number;
  method: string;
}
export interface GapCell {
  step: string;
  step_ru: string;
  skin_type: string;
  in_stock: number;
  total: number;
}
export interface Gaps {
  steps: string[];
  skin_types: string[];
  cells: GapCell[];
  holes: GapCell[];
}
export interface LeadTime {
  supplier_id: number;
  name: string;
  current_days: number;
  learned_days: number;
  stddev_days: number;
  n: number;
}
export interface ElasticityRow {
  kind: string;
  n: number;
  elasticity: number;
  units_before_per_day: number;
  units_after_per_day: number;
  note: string;
}
export interface Dialogue {
  session_id: number;
  user_id: number;
  phone: string;
  title: string;
  kind: "refusal" | "dropoff" | "vote";
  vote?: number;
  note?: string;
  snippet: string;
  at: string;
}
export interface CardRow {
  ext_id: string;
  name: string;
  brand?: string;
  shop_type?: string;
  step: string;
  kind: string;
  skin_types: string[];
  is_decorative: boolean;
  confidence: number;
  verified: boolean;
  summary: string;
  reason: string;
  image_url?: string;
}
export interface Variant {
  ext_id: string;
  name: string;
  volume_ml?: number;
  shade?: string;
  price: number;
  stock: number;
}
export interface VariantFamily {
  family: string;
  brand?: string;
  items: Variant[];
  price_min: number;
  price_max: number;
  stock: number;
}
export interface BrandRow {
  brand: string;
  skus: number;
  in_stock: number;
  revenue_30d: number;
  units_30d: number;
  avg_price: number;
}
export interface BrandProduct {
  ext_id: string;
  name: string;
  price: number;
  old_price?: number;
  image_url?: string;
  stock_by_shop: Record<string, number>;
  history: { at: string; price: number }[];
}
export interface BrandDetail {
  brand: string;
  shops: string[];
  products: BrandProduct[];
}
export interface Promotion {
  id: number;
  title: string;
  kind: "two_for_one" | "percent";
  brand: string;
  step: string;
  percent: number;
  starts_on: string;
  ends_on: string;
  segment: Record<string, unknown>;
  status: "draft" | "active" | "ended";
  sent_at?: string;
  sent_count: number;
  audience: number;
}
export interface TillReceipt {
  id: number;
  sold_at: string;
  total: number;
  shop: string;
  customer_ref?: string;
  customer?: { user_id: number; name: string; phone: string; ending: { name: string; ends_on: string; status: string; days_left: number }[] };
  lines: { product_id: number; name: string; qty: number; unit_price: number }[];
}
export interface Anomaly {
  kind: string;
  day: string;
  units: number;
  expected: number;
  z: number;
  direction: "spike" | "drop";
}

/** The gift and the pickup slot, chosen at confirmation. */
export interface CartOptions {
  gift_wrap?: boolean;
  gift_card?: string;
  pickup_source?: string;
  pickup_slot?: string;
}
