import type {
  AdminUser,
  ApiError,
  AuthResponse,
  Cart,
  CatalogueProduct,
  Client360,
  ClientNote,
  GuideMedia,
  ProductGuide,
  Progress,
  Recommendation,
  RoutineDraftStep,
  SlowMovers,
  CatalogueResponse,
  Check,
  ColumnMapping,
  CompatResult,
  ConfirmCartResponse,
  ConnectionKind,
  DecisionRow,
  Demand,
  Digest,
  DigestRange,
  EnrichRun,
  ExpiringRow,
  ForecastRow,
  InspectResponse,
  MarkdownMode,
  MarkdownModeChange,
  Markdowns,
  NudgeResponse,
  OnlineChannel,
  OrderDetail,
  OrderRow,
  Overview,
  LifecycleAnswer,
  LifecycleDefault,
  LifecycleDue,
  Notification,
  ProductBrief,
  ProductHit,
  PromptMiss,
  PromptStat,
  Suggestion,
  RefreshDecision,
  RefreshItemInput,
  RefreshReturn,
  RefreshStats,
  RefreshStatus,
  RefreshSummary,
  ReminderSettings,
  Retention,
  Routine,
  RoutineTime,
  SendMessageResponse,
  Series,
  SessionDetail,
  SessionSummary,
  SetupStatus,
  SkinContext,
  SkinEntry,
  SkinProfile,
  SkinTrend,
  SourceStatus,
  SourceView,
  SpinoffResponse,
  Streak,
  SuggestConceptsResponse,
  SyncRun,
  TagRun,
  User,
  UserRole,
  VisionResult,
  RepeatNudge,
  Correlation,
  RoutineCost,
  GlossaryItem,
  TimelineItem,
  Challenge,
  SkinPhoto,
  FamilyMember,
  PriceAlert,
  DeadStock,
  Gaps,
  LeadTime,
  ElasticityRow,
  Dialogue,
  CardRow,
  VariantFamily,
  BrandRow,
  BrandDetail,
  Promotion,
  TillReceipt,
  Anomaly,
  CartOptions,
} from "./types";

export class RequestError extends Error {
  readonly code: string;
  readonly status: number;
  readonly fields?: Record<string, string>;

  constructor(status: number, payload: ApiError) {
    super(payload.error || "Что-то пошло не так");
    this.status = status;
    this.code = payload.code || "UNKNOWN";
    this.fields = payload.fields;
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  // Built through Headers rather than spread. HeadersInit is also allowed to
  // be a Headers instance or an array of pairs, and spreading either of those
  // into an object yields numeric indices instead of header names — a request
  // sent with no headers at all, and nothing on screen to say why. Only the
  // CSV upload sets any today, so it never fired; the constructor accepts all
  // three shapes and keeps it that way.
  const headers = new Headers(init?.headers);
  if (!headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json");
  }

  const response = await fetch(`/api${path}`, {
    ...init,
    headers,
    credentials: "same-origin",
  });

  const text = await response.text();
  const payload = text ? JSON.parse(text) : {};

  if (!response.ok) {
    throw new RequestError(response.status, payload as ApiError);
  }

  return payload as T;
}

const post = (body?: unknown) =>
  ({ method: "POST", body: JSON.stringify(body ?? {}) }) satisfies RequestInit;

const put = (body?: unknown) =>
  ({ method: "PUT", body: JSON.stringify(body ?? {}) }) satisfies RequestInit;

/**
 * Multipart upload.
 *
 * A separate path from `request` because that one forces a JSON Content-Type,
 * and a multipart body needs the browser to set it — the boundary is generated
 * per request and cannot be written by hand. Setting it manually produces a
 * body the server cannot split, which fails as "no file attached" with the
 * file plainly attached.
 */
async function upload<T>(path: string, form: FormData): Promise<T> {
  const response = await fetch(`/api${path}`, {
    method: "POST",
    body: form,
    credentials: "same-origin",
  });

  const text = await response.text();
  const payload = text ? JSON.parse(text) : {};

  if (!response.ok) {
    throw new RequestError(response.status, payload as ApiError);
  }
  return payload as T;
}

/**
 * The name a recording is uploaded under.
 *
 * Only the extension matters, and it has to match what the browser actually
 * recorded: Chrome produces WebM, Firefox OGG, Safari MP4. The name was fixed
 * at "voice.webm" for all three, so every Safari and Firefox voice note went
 * to the transcriber labelled as a container it was not, and came back as an
 * error about a corrupted file that was not corrupted.
 */
function voiceFilename(audio: Blob): string {
  // The recorded type carries a codec parameter — "audio/webm;codecs=opus".
  const type = (audio.type.split(";")[0] ?? "").trim().toLowerCase();
  switch (type) {
    case "audio/ogg":
    case "audio/opus":
      return "voice.ogg";
    case "audio/mp4":
    case "audio/x-m4a":
    case "audio/m4a":
    case "audio/aac":
      return "voice.m4a";
    case "audio/mpeg":
      return "voice.mp3";
    case "audio/wav":
    case "audio/x-wav":
      return "voice.wav";
    default:
      return "voice.webm";
  }
}

export const api = {
  register: (phone: string, password: string, name: string) =>
    request<AuthResponse>("/auth/register", post({ phone, password, name })),

  login: (phone: string, password: string) =>
    request<AuthResponse>("/auth/login", post({ phone, password })),

  logout: () => request<{ status: string }>("/auth/logout", post()),

  me: () => request<User>("/auth/me"),

  /* ---- Chat ---- */

  listSessions: () =>
    request<{ sessions: SessionSummary[] }>("/sessions").then((r) => r.sessions),

  createSession: () => request<SessionSummary>("/sessions", post()),
  /** Slow movers: what the second markdown rule holds, and its switch. */
  slowMovers: () => request<SlowMovers>("/analytics/markdowns/slow"),
  setSlowMode: (mode: string, days: number) =>
    request<SlowMovers>("/analytics/markdowns/slow/mode", post({ mode, days })),
  /** What to offer this person given what they buy. */
  recommendations: () =>
    request<{ items: Recommendation[] }>("/me/recommendations").then((r) => r.items ?? []),
  /** Everything the app knows about the signed-in person, and the notes. */
  profile360: () => request<Client360>("/me/profile"),
  adminProfile360: (userId: number) => request<Client360>(`/admin/users/${userId}/profile`),
  addNote: (note: string) => request<ClientNote>("/me/notes", post({ note })),
  adminAddNote: (userId: number, note: string) =>
    request<ClientNote>(`/admin/users/${userId}/notes`, post({ note })),
  deleteNote: (id: number) => request<{ ok: boolean }>(`/me/notes/${id}`, { method: "DELETE" }),
  setMemory: (enabled: boolean) => request<{ ok: boolean }>("/me/settings", put({ memory_enabled: enabled })),
  /** One line of activity for the analytics (app opened, screen shown); fire and forget. */
  event: (kind: string, payload?: Record<string, unknown>) =>
    request<{ ok: boolean }>("/me/events", post({ kind, payload: payload ?? {} })).catch(() => ({ ok: false })),
  /** What runs out or has gone off, and the answers. */
  lifecycle: () => request<{ items: LifecycleDue[] }>("/me/lifecycle").then((r) => r.items ?? []),
  answerLifecycle: (id: number, answer: "ended" | "still" | "never") =>
    request<LifecycleAnswer>(`/me/lifecycle/${id}/answer`, post({ answer })),
  notifications: () =>
    request<{ items: Notification[] }>("/me/notifications").then((r) => r.items ?? []),
  markNotification: (id: number, action: "read" | "dismiss") =>
    request<{ ok: boolean }>(`/me/notifications/${id}`, post({ action })),
  lifecycleDefaults: () =>
    request<{ items: LifecycleDefault[] }>("/admin/lifecycle/defaults").then((r) => r.items ?? []),
  setLifecycleDefault: (d: LifecycleDefault) =>
    request<{ ok: boolean }>(`/admin/lifecycle/defaults/${d.step}`, put(d)),
  setProductLifecycle: (productId: number, body: { usage_days: number; shelf_life_days: number }) =>
    request<{ ok: boolean }>(`/admin/products/${productId}/lifecycle`, {
      method: "PATCH",
      body: JSON.stringify(body),
    }),
  rebuildLifecycles: () => request<{ rows: number }>("/admin/lifecycle/rebuild", post()),
  /** The chips under an empty chat: popular requests and personal ones. */
  suggestions: () => request<{ items: Suggestion[] }>("/chat/suggestions").then((r) => r.items),
  /** What people ask the assistant most, for the admin. */
  adminPrompts: () => request<{ items: PromptStat[] }>("/admin/prompts").then((r) => r.items),
  promptMisses: () =>
    request<{ misses: PromptMiss[] }>("/prompt-misses?limit=40").then((r) => r.misses ?? []),

  getSession: (id: number) => request<SessionDetail>(`/sessions/${id}`),

  deleteSession: (id: number) =>
    request<{ status: string }>(`/sessions/${id}`, { method: "DELETE" }),

  sendMessage: (sessionId: number, content: string) =>
    request<SendMessageResponse>(
      `/sessions/${sessionId}/messages`,
      post({ content }),
    ),

  /**
   * Agreement to a list, named by the message that showed it.
   *
   * It is a call of its own rather than a message, because a message can never
   * be an unambiguous yes: "да, только без моркови" agrees and corrects at
   * once. This is the only thing that assembles a basket.
   */
  approvePlan: (sessionId: number, messageId: number) =>
    request<SendMessageResponse>(
      `/sessions/${sessionId}/approve`,
      post({ message_id: messageId }),
    ),

  /** Ends the questions early and shows the list. Not agreement — the list
   *  still has to be approved afterwards. */
  skipQuestions: (sessionId: number) =>
    request<SendMessageResponse>(`/sessions/${sessionId}/skip-questions`, post()),

  /** Starts a fresh chat for what a closed basket never managed to buy. */
  spinoff: (sessionId: number) =>
    request<SpinoffResponse>(`/sessions/${sessionId}/spinoff`, post()),

  /* ---- One product ---- */

  // What a shelf QR resolves to.
  //
  // The label printed on the shelf carries an id and nothing else, because a
  // name printed into a URL is wrong the first time the shop renames anything
  // — and the labels are printed once. So the id has to be turned back into a
  // name before the buyer can be shown what they scanned.
  product: (id: number) => request<ProductBrief>(`/products/${id}`),

  /* ---- Cart ---- */

  selectProduct: (itemId: number, productId: number, qty?: number) =>
    request<Cart>(
      `/cart/items/${itemId}/select`,
      post({ product_id: productId, qty }),
    ),

  excludeItem: (itemId: number, excluded: boolean) =>
    request<Cart>(`/cart/items/${itemId}/exclude`, post({ excluded })),

  addAlternative: (itemId: number, productId: number) =>
    request<Cart>(
      `/cart/items/${itemId}/alternative`,
      post({ product_id: productId }),
    ),

  deleteItem: (itemId: number) =>
    request<Cart>(`/cart/items/${itemId}`, { method: "DELETE" }),

  clearCart: (sessionId: number) =>
    request<Cart>(`/sessions/${sessionId}/cart`, { method: "DELETE" }),

  confirmCart: (sessionId: number, redeemPoints = 0, options?: CartOptions) =>
    request<ConfirmCartResponse>(
      `/sessions/${sessionId}/cart/confirm`,
      post({ redeem_points: redeemPoints, ...(options ?? {}) }),
    ),

  /* ---- Admin ---- */

  listSources: () =>
    request<{ sources: SourceView[] }>("/admin/sources").then((r) => r.sources),

  createSource: (body: {
    code: string;
    name: string;
    category: string;
    description?: string;
    disclaimer?: string;
    exclude_rx?: boolean;
    status?: SourceStatus;
  }) => request<SourceView>("/admin/sources", post(body)),

  updateSource: (
    id: number,
    body: {
      name: string;
      category: string;
      description?: string;
      disclaimer?: string;
      exclude_rx: boolean;
      status: SourceStatus;
    },
  ) => request<SourceView>(`/admin/sources/${id}`, put(body)),

  saveConnection: (
    id: number,
    body: {
      kind: ConnectionKind;
      secret?: string;
      table?: string;
      url?: string;
      items_path?: string;
      mapping: ColumnMapping;
      interval_seconds?: number;
    },
  ) => request<SourceView>(`/admin/sources/${id}/connection`, put(body)),

  inspectSource: (
    id: number,
    body: {
      kind: ConnectionKind;
      secret?: string;
      table?: string;
      url?: string;
      sample?: string;
    },
  ) => request<InspectResponse>(`/admin/sources/${id}/inspect`, post(body)),

  listTables: (id: number, secret?: string) =>
    request<{ tables: string[] }>(
      `/admin/sources/${id}/tables`,
      post({ secret }),
    ).then((r) => r.tables),

  syncSource: (id: number) =>
    request<SyncRun>(`/admin/sources/${id}/sync`, post()),

  uploadCSV: (id: number, body: string) =>
    request<SyncRun>(`/admin/sources/${id}/upload`, {
      method: "POST",
      headers: { "Content-Type": "text/csv" },
      body,
    }),

  syncRuns: (id: number) =>
    request<{ runs: SyncRun[] }>(`/admin/sources/${id}/runs`).then((r) => r.runs),

  suggestConcepts: (id: number) =>
    request<SuggestConceptsResponse>(
      `/admin/sources/${id}/concepts/suggest`,
      post(),
    ),

  applyConcepts: (id: number, concepts: SuggestConceptsResponse["concepts"]) =>
    request<{ message: string }>(
      `/admin/sources/${id}/concepts`,
      post({ concepts }),
    ),

  tagCatalogue: (id: number) =>
    request<TagRun>(`/admin/sources/${id}/concepts/all`, post()),

  catalogue: (params: {
    sourceId?: number;
    q?: string;
    includeDeleted?: boolean;
    missingIngredients?: boolean;
    limit?: number;
    offset?: number;
  }) => {
    const query = new URLSearchParams();
    if (params.sourceId) query.set("source_id", String(params.sourceId));
    if (params.q) query.set("q", params.q);
    if (params.includeDeleted) query.set("include_deleted", "true");
    if (params.missingIngredients) query.set("missing_ingredients", "true");
    query.set("limit", String(params.limit ?? 50));
    query.set("offset", String(params.offset ?? 0));

    return request<CatalogueResponse>(`/admin/catalogue?${query.toString()}`);
  },

  /**
   * The label off the box, typed in by hand.
   *
   * Returns the whole row rather than an acknowledgement, so the page can put
   * the server's own version of the text back on screen — trimmed, and with
   * the "состава нет" marker resolved by the side that decides it — instead of
   * echoing what was in the textarea and hoping the two agree.
   */
  setIngredients: (productId: number, ingredients: string) =>
    request<CatalogueProduct>(`/admin/products/${productId}/ingredients`, {
      method: "PATCH",
      body: JSON.stringify({ ingredients }),
    }),

  listAdminUsers: () =>
    request<{ users: AdminUser[] }>("/admin/users").then((r) => r.users),

  setUserRole: (id: number, role: UserRole) =>
    request<AdminUser>(`/admin/users/${id}/role`, put({ role })),

  grantAccess: (id: number, sourceId: number, level: "read" | "manage") =>
    request<{ status: string }>(
      `/admin/users/${id}/grants`,
      post({ source_id: sourceId, level }),
    ),

  revokeAccess: (id: number, sourceId: number) =>
    request<{ status: string }>(`/admin/users/${id}/grants/${sourceId}`, {
      method: "DELETE",
    }),

  /* ---- Setup ---- */

  setupStatus: () => request<SetupStatus>("/setup/status"),



  /**
   * The structural reading of one shop's catalogue.
   *
   * The worker does this on a timer without being asked. This exists so an
   * admin who has just loaded a catalogue does not have to wait for the next
   * tick to see it take effect — and so the progress is visible while it runs.
   */
  enrichSource: (id: number) =>
    request<EnrichRun>(`/admin/sources/${id}/enrich`, post()),

  /* ---- Голос и фото ---- */

  /**
   * A voice note becomes text the buyer confirms, not a search that just
   * happens.
   *
   * Speech recognition on a shop floor mishears brand names, and a system that
   * silently searched for whatever it thought it heard would give baffling
   * results with no way to see why. The transcript lands in the composer; the
   * person reads it, fixes it if needed, and presses send.
   */
  transcribe: (audio: Blob, source: string, filename = voiceFilename(audio)) => {
    const form = new FormData();
    form.append("audio", audio, filename);
    form.append("source", source);
    return upload<{ text: string }>("/voice/transcribe", form);
  },

  /**
   * Photographs are recognised and matched in one call.
   *
   * Deliberately not two: a client that could recognise without matching is a
   * client that shows "мы нашли: Cerapure сыворотка" before checking whether
   * it is on the shelf.
   */
  recognise: (photos: File[], source: string, hint = "", sessionId?: number | null) => {
    const form = new FormData();
    for (const p of photos) form.append("photo", p, p.name);
    form.append("source", source);
    if (hint) form.append("hint", hint);
    // The server keeps the reading beside the conversation, so a question
    // asked in words a moment later («а этот товар у вас есть?») refers to
    // the picture rather than to nothing.
    if (sessionId) form.append("session_id", String(sessionId));
    return upload<VisionResult>("/vision/recognise", form);
  },

  /* ---- Дневник кожи ---- */

  skinProfile: () => request<SkinProfile>("/skin/profile"),

  saveSkinProfile: (profile: Omit<SkinProfile, "user_id">) =>
    request<SkinProfile>("/skin/profile", put(profile)),

  /** The last `days` of the diary, newest first. */
  skinEntries: (days = 30) =>
    request<{ entries: SkinEntry[] }>(`/skin/entries?days=${days}`).then(
      (r) => r.entries,
    ),

  /** Re-saving a date replaces that day: people correct yesterday. */
  saveSkinEntry: (entry: SkinEntry) =>
    request<SkinEntry>("/skin/entries", post(entry)),

  /** The last window against the one before it; nothing more is claimed. */
  skinTrends: (days = 14) =>
    request<{ trends: SkinTrend[] }>(`/skin/trends?days=${days}`).then(
      (r) => r.trends,
    ),

  /** The plan the person is on. Built and written down on the first ask. */
  routine: (time: RoutineTime) => request<Routine>(`/skin/routine?time=${time}`),

  /** A new plan from today's shelf, replacing the current one. */
  rebuildRoutine: (time: RoutineTime) =>
    request<Routine>(`/skin/routine?time=${time}`, post()),

  /* ---- Трекер ---- */

  checks: (day: string) =>
    request<{ day: string; checks: Check[] }>(`/skin/checks?day=${day}`).then((r) => r.checks),

  setCheck: (check: Check) => request<Check>("/skin/checks", put(check)),

  streak: (days = 42) => request<Streak>(`/skin/streak?days=${days}`),

  /** A basic face from the shelf, step by step. */
  makeup: () => request<Routine>("/skin/makeup"),

  compat: (productIds: number[], names: string[]) =>
    request<CompatResult>("/skin/compat", post({ product_ids: productIds, names })),

  searchProducts: (q: string) =>
    request<{ products: ProductHit[] }>(`/skin/products?q=${encodeURIComponent(q)}`).then(
      (r) => r.products,
    ),

  skinContext: (lat?: number, lon?: number) =>
    request<SkinContext>(
      lat !== undefined && lon !== undefined ? `/skin/context?lat=${lat}&lon=${lon}` : "/skin/context",
    ),
  /* ---- 2026-09-10: the roadmap's ideas ---- */
  correlations: () => request<{ items: Correlation[] }>("/skin/correlations").then((r) => r.items),
  routineCost: () => request<RoutineCost>("/skin/cost"),
  glossary: () => request<{ items: GlossaryItem[] }>("/skin/glossary").then((r) => r.items),
  timeline: () => request<{ items: TimelineItem[] }>("/skin/timeline").then((r) => r.items),
  challenges: () => request<{ items: Challenge[] }>("/skin/challenges").then((r) => r.items),
  joinChallenge: (id: number) => request<{ items: Challenge[] }>(`/skin/challenges/${id}/join`, post()).then((r) => r.items),
  deleteSkinEntry: (date: string) => request<{ ok: boolean }>(`/skin/entries/${date}`, { method: "DELETE" }),
  photos: () => request<{ items: SkinPhoto[] }>("/me/photos").then((r) => r.items),
  addPhoto: (file: File, takenOn: string, label: SkinPhoto["label"], note = "") => {
    const form = new FormData();
    form.append("file", file);
    form.append("taken_on", takenOn);
    form.append("label", label);
    form.append("note", note);
    return upload<SkinPhoto>("/me/photos", form);
  },
  deletePhoto: (id: number) => request<{ ok: boolean }>(`/me/photos/${id}`, { method: "DELETE" }),
  family: () => request<{ items: FamilyMember[] }>("/me/family").then((r) => r.items),
  saveFamilyMember: (m: Partial<FamilyMember>) =>
    m.id ? request<FamilyMember>(`/me/family/${m.id}`, put(m)) : request<FamilyMember>("/me/family", post(m)),
  deleteFamilyMember: (id: number) => request<{ ok: boolean }>(`/me/family/${id}`, { method: "DELETE" }),
  priceAlerts: () => request<{ items: PriceAlert[] }>("/me/alerts").then((r) => r.items),
  setPriceAlert: (productId: number) => request<PriceAlert>(`/products/${productId}/alert`, post()),
  deletePriceAlert: (productId: number) => request<{ ok: boolean }>(`/products/${productId}/alert`, { method: "DELETE" }),
  voteMessage: (sessionId: number, messageId: number, vote: 1 | -1, note = "") =>
    request<{ ok: boolean }>(`/sessions/${sessionId}/messages/${messageId}/vote`, post({ vote, note })),
  /* admin boards */
  deadStock: () => request<DeadStock>("/analytics/deadstock"),
  gaps: () => request<Gaps>("/analytics/gaps"),
  supply: () => request<{ lead_times: LeadTime[]; elasticity: ElasticityRow[] }>("/analytics/supply"),
  applyLeadTimes: () => request<{ updated: number }>("/analytics/supply/leadtimes/apply", post()),
  dialogues: (kind: "refusals" | "dropoffs" | "votes", days = 30) =>
    request<{ items: Dialogue[] }>(`/analytics/dialogues?kind=${kind}&days=${days}`).then((r) => r.items),
  cardQueue: () => request<{ items: CardRow[] }>("/analytics/cards/queue").then((r) => r.items),
  saveCard: (extId: string, body: { step: string; kind: string; skin_types: string[]; is_decorative: boolean }) =>
    request<{ ok: boolean }>(`/analytics/cards/${encodeURIComponent(extId)}`, put(body)),
  variants: (q = "") => request<{ items: VariantFamily[] }>(`/analytics/variants?q=${encodeURIComponent(q)}`).then((r) => r.items),
  brands: () => request<{ items: BrandRow[] }>("/analytics/brands").then((r) => r.items),
  brand: (brand: string) => request<BrandDetail>(`/analytics/brands/${encodeURIComponent(brand)}`),
  promotions: () => request<{ items: Promotion[] }>("/analytics/promotions").then((r) => r.items),
  savePromotion: (p: Partial<Promotion>) =>
    p.id ? request<Promotion>(`/analytics/promotions/${p.id}`, put(p)) : request<Promotion>("/analytics/promotions", post(p)),
  sendPromotion: (id: number) => request<{ sent: number }>(`/analytics/promotions/${id}/send`, post()),
  tillReceipt: (id: number) => request<TillReceipt>(`/analytics/till/receipts/${id}`),
  tillLink: (receiptId: number, phone: string) => request<TillReceipt>("/analytics/till/link", post({ receipt_id: receiptId, phone })),
  anomalies: (day?: string) => request<{ day: string; items: Anomaly[] }>(`/analytics/anomalies${day ? `?day=${day}` : ""}`),

  /** The routine by hand. */
  saveRoutine: (time: RoutineTime, steps: RoutineDraftStep[]) =>
    request<Routine>(
      "/skin/routine",
      // Only what the server takes: it rejects unknown members, and the editor
      // keeps the product's name, price and picture beside each step.
      put({
        time_of_day: time,
        steps: steps.map((s) => ({
          kind: s.kind,
          product_id: s.product_id ?? 0,
          days_of_week: s.days_of_week,
          note: s.note ?? "",
        })),
      }),
    ),
  /** What changed over the care, with the paragraph written over the numbers. */
  progressNarrative: () => request<{ text: string; progress: Progress }>("/me/progress/narrative"),
  /** «Как пользоваться» for one product, when the shop wrote one. */
  productGuide: (productId: number) => request<ProductGuide>(`/products/${productId}/guide`),
  saveGuide: (productId: number, guide: ProductGuide) =>
    request<ProductGuide>(`/admin/products/${productId}/guide`, put(guide)),
  uploadFile: async (file: File, kind = "guide"): Promise<GuideMedia> => {
    const form = new FormData();
    form.append("file", file);
    form.append("kind", kind);
    const response = await fetch("/api/admin/files", { method: "POST", body: form, credentials: "same-origin" });
    const payload = (await response.json()) as GuideMedia & ApiError;
    if (!response.ok) throw new RequestError(response.status, payload);
    return payload;
  },

  /** Flip one of today's flags — «тренировка», «много солнца» — and get the refreshed context back. */
  setDayFlag: (key: string, on: boolean) =>
    request<SkinContext>("/skin/context/day", put({ key, on })),

  reminders: () => request<ReminderSettings>("/skin/reminders"),

  saveReminders: (s: Omit<ReminderSettings, "push_configured" | "push_subscribed">) =>
    request<ReminderSettings>("/skin/reminders", put(s)),

  pushKey: () => request<{ enabled: boolean; key: string }>("/skin/push/key"),

  pushSubscribe: (sub: { endpoint: string; keys: { p256dh: string; auth: string } }) =>
    request<{ status: string }>("/skin/push/subscribe", post(sub)),

  pushUnsubscribe: (endpoint: string) =>
    request<{ status: string }>("/skin/push/subscribe", {
      method: "DELETE",
      body: JSON.stringify({ endpoint }),
    }),

  pushTest: () => request<{ sent: number }>("/skin/push/test", post()),

  /* ---- Refresh (the take-back programme) ---- */

  refresh: () => request<RefreshSummary>("/refresh"),

  declareReturn: (items: RefreshItemInput[], note?: string) =>
    request<RefreshReturn>("/refresh/returns", post({ items, note })),

  cancelReturn: (id: number) =>
    request<{ status: string }>(`/refresh/returns/${id}`, { method: "DELETE" }),

  refreshStats: () => request<RefreshStats>("/analytics/refresh"),

  /** The shop's own online orders and ABC for a month; the latest when no month is given. */
  online: (month?: string) => request<OnlineChannel>(`/analytics/online${month ? `?month=${month}` : ""}`),

  refreshReturns: (status: RefreshStatus | "all" = "pending", code = "") =>
    request<{ returns: RefreshReturn[] }>(
      `/analytics/refresh/returns?status=${status}&code=${encodeURIComponent(code)}`,
    ).then((r) => r.returns),

  decideReturn: (id: number, body: RefreshDecision) =>
    request<RefreshReturn>(`/analytics/refresh/returns/${id}/decide`, post(body)),

  /* ---- Repeat purchases ---- */

  /**
   * Lets the assistant open the conversation, if it has anything to open it
   * with.
   *
   * A POST because it writes a message into the buyer's chat. It is called on
   * every mount, which is on purpose: the rules that stop it being a nag —
   * once a day, once per product per cycle — live on the server, where a
   * reload cannot get past them.
   */
  nudge: () => request<NudgeResponse>("/repeat/nudge", post()),

  /** What the receipts say this buyer buys on a rhythm, soonest first. */
  repeatMine: () => request<RepeatNudge[]>("/repeat/mine"),

  /* ---- Analytics ---- */

  overview: () => request<Overview>("/analytics/overview"),

  orders: (status?: string) =>
    request<{ orders: OrderRow[] }>(
      `/analytics/orders${status ? `?status=${encodeURIComponent(status)}` : ""}`,
    ),

  order: (id: number) => request<OrderDetail>(`/analytics/orders/${id}`),

  expiring: () => request<{ expiring: ExpiringRow[] }>("/analytics/expiring"),

  retention: () => request<Retention>("/analytics/retention"),

  markdowns: () => request<Markdowns>("/analytics/markdowns"),

  /** The one control on the admin side that changes what a buyer is charged. */
  setMarkdownMode: (mode: MarkdownMode) =>
    request<MarkdownModeChange>("/analytics/markdowns/mode", post({ mode })),

  forecasts: () => request<{ forecasts: ForecastRow[] }>("/analytics/forecasts"),

  digests: () => request<{ digests: Digest[] }>("/analytics/digests"),

  digest: (date: string) => request<Digest>(`/analytics/digests?date=${date}`),

  /** A period rather than a day: flows summed, levels taken from its last day. */
  digestRange: (from: string, to: string) =>
    request<DigestRange>(`/analytics/digests?from=${from}&to=${to}`),

  decisions: (limit = 100) =>
    request<{ decisions: DecisionRow[] }>(`/analytics/decisions?limit=${limit}`),

  /** What shoppers asked for and the shelf could not answer. `days` of 0 is
      every request ever recorded. */
  demand: (days = 30) => request<Demand>(`/analytics/demand?days=${days}`),

  /** Everything the charts draw, in one call. */
  series: (days = 90) => request<Series>(`/analytics/series?days=${days}`),
};
