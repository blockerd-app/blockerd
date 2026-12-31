export type Summary = {
  total: number;
  blocked: number;
  cached: number;
  unique_domains: number;
  percent_blocked: number;
  blocklist_size: number;
  enabled: boolean;
  until: number;
};
export type DomainCount = { domain: string; count: number };
export type ClientStat = {
  name: string;
  vendor?: string;
  device_type?: string;
  mac?: string;
  hostname?: string;
  total: number;
  blocked: number;
  allowed: number;
};
export type ImportResult = {
  dry_run: boolean;
  lists: { added: number; existing: number; invalid: string[] };
  rules: {
    added: number;
    merged: number;
    unchanged: number;
    invalid: { domain: string; error: string }[];
  };
  clients: { matched: number; created: number };
  groups?: { added: number; merged: number };
  schedules?: { added: number; existing: number };
  apps?: { services_added: number; safesearch_added: number };
  local_dns?: {
    records_added: number;
    records_existing: number;
    rules_added: number;
    config_updated: boolean;
  };
  settings?: {
    upstreams_updated: boolean;
    retain_days_updated: boolean;
    encrypted_dns_updated: boolean;
    webhooks_added: number;
    webhooks_existing: number;
  };
  sso?: {
    updated: boolean;
    provider?: string;
    enabled: boolean;
  };
  warnings?: string[];
};
export type MigrateImportResult = ImportResult & {
  source: string;
  source_label: string;
  local_records: {
    added: number;
    existing: number;
    invalid: { domain: string; error: string }[];
  };
  warnings: string[];
};
export type Bucket = { t: number; total: number; blocked: number };
export type Query = {
  time: string;
  domain: string;
  qtype: string;
  client: string;
  blocked: boolean;
  cached: boolean;
  ms: number;
  upstream?: string;
  answer?: string;
};
export type QueryPage = {
  rows: Query[];
  total: number;
  capped: boolean;
  page: number;
  limit: number;
};
export type BreakdownSlice = { name: string; count: number };
export type QueryBreakdown = {
  total: number;
  hours: number;
  outcomes: BreakdownSlice[];
  qtypes: BreakdownSlice[];
  upstreams: BreakdownSlice[];
};
export type QueryRetention = {
  retain_days: number;
  default_days: number;
  deleted?: number;
};
export type List = {
  id: number;
  url: string;
  enabled: boolean;
  count: number;
  updated: number;
  error: string;
};
export type Client = {
  id: string;
  name: string;
  auto: boolean;
  last_seen: number;
  online: boolean;
  paused: boolean;
  pause_until: number;
  ips: string[];
  enrolled: boolean;
  revoked: boolean;
  mac?: string;
  vendor?: string;
  hostname?: string;
  device_type?: string;
};
export type DiscoveryStats = {
  checked: number;
  updated: number;
  renamed: number;
  hostnames_found: number;
  macs_found: number;
  vendors_found: number;
  duration_ms: number;
};
export type GroupColor = "periwinkle" | "sage" | "rose" | "amber" | "slate";
export type ClientGroup = {
  id: string;
  name: string;
  color: GroupColor;
  description: string;
  clients: string[];
  categories: string[];
  created_at: number;
};
export type ScheduleAction = "block_categories" | "block_domains" | "block_all";
export type Schedule = {
  id: string;
  name: string;
  enabled: boolean;
  days: number[];
  start_time: string;
  end_time: string;
  timezone: string;
  global: boolean;
  group_ids: string[];
  client_ids: string[];
  action: ScheduleAction;
  categories: string[];
  domains: string[];
  created_at: number;
  active_now: boolean;
};
export type SchedulesListResp = {
  schedules: Schedule[];
  server_time: string;
  server_tz: string;
  server_weekday: number;
};
export type SSOUser = {
  email: string;
  name: string;
  groups: string[];
  provider: "oidc" | "saml" | string;
};
export type Me = {
  role: "admin" | "readonly" | "client";
  mode?: "standalone" | "server";
  auth?: "sso" | "token" | "none";
  user?: SSOUser;
  client?: { id: string; name: string };
};
export type AuthInfo = {
  sso_enabled: boolean;
  provider: "oidc" | "saml" | "";
  provider_name: string;
  allow_token_login: boolean;
  auth_required: boolean;
  mode: "standalone" | "server";
  pro_available?: boolean;
};
export type SSOConfigPublic = {
  enabled: boolean;
  provider: "oidc" | "saml" | "";
  provider_name: string;
  base_url: string;
  allow_token_login: boolean;
  session_hours: number;
  oidc_issuer: string;
  oidc_client_id: string;
  has_oidc_client_secret: boolean;
  oidc_scopes: string;
  oidc_groups_claim: string;
  saml_entity_id: string;
  saml_idp_metadata_url: string;
  saml_idp_entity_id: string;
  saml_idp_sso_url: string;
  saml_idp_cert_pem: string;
  saml_groups_attr: string;
  saml_email_attr: string;
  saml_name_attr: string;
  admin_groups: string[];
  readonly_groups: string[];
  default_role: "" | "readonly";
};
export type SSOConfigUpdate = Omit<SSOConfigPublic, "has_oidc_client_secret"> & {
  oidc_client_secret?: string;
  clear_client_secret?: boolean;
};
export type SSOConfigResp = {
  config: SSOConfigPublic;
  active_sessions: number;
  endpoints: {
    base_url: string;
    oidc_redirect_uri: string;
    saml_acs_url: string;
    saml_metadata_url: string;
    saml_entity_id: string;
  };
};
export type OIDCTestResp = {
  ok: boolean;
  issuer: string;
  authorization_endpoint: string;
  token_endpoint: string;
  userinfo_endpoint: string;
  jwks_uri: string;
  jwks_key_count: number;
};
export type SAMLMetadataResp = {
  entity_id: string;
  sso_url: string;
  cert_pem: string;
};
export type Category = {
  id: string;
  name: string;
  description: string;
  group: string;
  icon: string;
  enabled: boolean;
  global: boolean;
  clients: string[];
  count: number;
  updated: number;
  error: string;
  sources: string[];
};
export type CategoryUpdate = {
  enabled?: boolean;
  global?: boolean;
  clients?: string[];
};
export type BlockedService = {
  id: string;
  name: string;
  group: string;
  description: string;
  domains: string[];
  enabled: boolean;
  global: boolean;
  group_ids: string[];
  client_ids: string[];
};
export type SafeSearchEngine = {
  id: string;
  name: string;
  description: string;
  supports_modes: boolean;
  target: string;
  target_strict: string;
  target_moderate?: string;
  domains: string[];
  enabled: boolean;
  mode: "strict" | "moderate" | string;
  global: boolean;
  group_ids: string[];
  client_ids: string[];
};
export type UpstreamsConfig = {
  upstreams: string[];
  system: string[];
  defaults: string[];
};
export type LocalDNSRecord = {
  id: string;
  name: string;
  type: "A" | "AAAA" | "CNAME";
  value: string;
  ttl?: number;
  comment?: string;
};
export type LocalDNSForwardRule = {
  id: string;
  name?: string;
  enabled: boolean;
  zones: string[];
  servers: string[];
};
export type LocalDNSConfig = {
  upstream: string;
  domains: string[];
  reverse: boolean;
  single_label: boolean;
  mdns: boolean;
  rules?: LocalDNSForwardRule[];
};
export type LocalDNSTestResult = {
  name: string;
  type: string;
  matched: boolean;
  rule?: string;
  rule_id?: string;
  zone?: string;
  servers?: string[];
  server?: string;
  rcode?: string;
  answers?: string[];
  latency_ms: number;
  error?: string;
};
export type AlertProvider = "slack" | "discord" | "ntfy" | "gotify" | "generic";
export type AlertEventType = "blocklist_error" | "upstream_down" | "threat_alert" | "new_client";
export type AlertWebhook = {
  id: string;
  name: string;
  provider: AlertProvider;
  url: string;
  token?: string;
  has_token?: boolean;
  enabled: boolean;
  events: AlertEventType[];
  created_at?: number;
  last_sent_at?: number;
  last_error?: string;
};
export type AlertDelivery = {
  time: number;
  webhook_id: string;
  webhook_name: string;
  provider: string;
  event: string;
  title: string;
  ok: boolean;
  status_code?: number;
  error?: string;
  latency_ms: number;
};
export type AlertsListResp = {
  webhooks: AlertWebhook[];
  deliveries: AlertDelivery[];
};

export type EncryptedCertMode = "files" | "pem" | "autocert" | "selfsigned";
export type PQMode = "hybrid" | "strict";
export type PQHandshakeStats = {
  pq_handshakes: number;
  classical_handshakes: number;
  last_curve?: string;
  last_tls_version?: string;
  last_pq: boolean;
  last_at?: string;
};
export type PQCStatus = {
  ready: boolean;
  mode: PQMode;
  standard: string;
  supported_groups: string[];
  inbound: PQHandshakeStats;
  outbound: PQHandshakeStats;
};
export type EncryptedDNSConfig = {
  hostname: string;
  doh_enabled: boolean;
  doh_addr: string;
  doh_port: number;
  doh_trust_xff: boolean;
  dot_enabled: boolean;
  dot_addr: string;
  dot_port: number;
  cert_mode: EncryptedCertMode;
  cert_file: string;
  key_file: string;
  cert_pem?: string;
  key_pem?: string;
  autocert_domain: string;
  autocert_cache_dir?: string;
  pq_mode?: PQMode;
};
export type EncryptedCertInfo = {
  valid: boolean;
  subject?: string;
  issuer?: string;
  key_alg?: string;
  dns_names?: string[];
  ips?: string[];
  not_after?: string;
  days_left?: number;
  self_signed?: boolean;
  error?: string;
};
export type EncryptedDNSStatus = {
  config: EncryptedDNSConfig;
  has_key_pem: boolean;
  doh_running: boolean;
  dot_running: boolean;
  doh_bound?: string;
  dot_bound?: string;
  doh_error?: string;
  dot_error?: string;
  doh_url?: string;
  dot_host?: string;
  cert: EncryptedCertInfo;
  server_ips: string[];
  pqc?: PQCStatus;
};
export type DebugRuleMatch = {
  id: number;
  pattern: string;
  type: "Domain" | "Wildcard" | "Regex" | string;
  scope: string;
  matched_on: string;
};
export type DebugCategoryMatch = {
  category_id: string;
  category_name: string;
  matched_domain: string;
  feed_url: string;
  scope: string;
  applies: boolean;
};
export type DebugListMatch = {
  list_id: number;
  url: string;
  matched_domain: string;
};
export type DebugLocalMatch = {
  kind: string;
  records?: LocalDNSRecord[];
  ptr_names?: string[];
  upstream?: string;
};
export type DebugStep = {
  stage: string;
  label: string;
  status: "pass" | "block" | "allow" | "local" | "paused" | "hit" | "miss" | string;
  overridden?: boolean;
  detail: string;
  rule_matches?: DebugRuleMatch[];
  category_matches?: DebugCategoryMatch[];
  list_matches?: DebugListMatch[];
  local_match?: DebugLocalMatch;
  answers?: string[];
  cache_state?: string;
  cache_rcode?: string;
  ttl_sec?: number;
};
export type DebugProbeResult = {
  answers?: string[];
  rcode: string;
  upstream?: string;
  ms: number;
  error?: string;
};
export type DebugDomainResult = {
  domain: string;
  qtype: string;
  client_id?: string;
  client_name?: string;
  verdict: "blocked" | "allowed" | "local" | "paused" | string;
  decided_by: string;
  summary: string;
  blocking_enabled: boolean;
  global_paused: boolean;
  client_paused: boolean;
  suffixes_checked: string[];
  steps: DebugStep[];
  resolution?: DebugProbeResult;
};

export type CacheEntry = {
  domain: string;
  qtype: string;
  rcode: string;
  answers?: string[];
  hits: number;
  ttl_sec: number;
  orig_ttl: number;
  state: "fresh" | "prefetch" | "stale" | string;
};
export type CacheStats = {
  entries: number;
  capacity: number;
  hits: number;
  misses: number;
  fresh: number;
  prefetch: number;
  stale: number;
  positive: number;
  negative: number;
  by_type: Record<string, number>;
};
export type CacheSnapshot = {
  entries: number;
  stats: CacheStats;
  rows: CacheEntry[];
  total: number;
  page: number;
  limit: number;
};

export type Pending = { id: string; name: string; ip: string; at: number };
export type BlockingState = { enabled: boolean; until: number };
export type Rule = {
  id: number;
  domain: string;
  kind: "allow" | "deny" | "";
  global: boolean;
  clients: string[];
};
export type NewRule = {
  domain: string;
  kind: "allow" | "deny" | "";
  scope: "all" | "clients" | "self";
  clients?: string[];
};
export type UpdateStatus = {
  enabled: boolean;
  current_version: string;
  latest_version?: string;
  update_available: boolean;
  download_url: string;
  release_notes_url?: string;
  checked_at?: number;
  error?: string;
};

export type LicenseStatus = {
  licensed: boolean;
  plan: string;
  features: string[];
  id?: string;
  email?: string;
  issued_at?: string;
  expires_at?: string;
  lease_expires_at?: string;
  machine_id?: string;
  license_server?: string;
  expired?: boolean;
  is_trial?: boolean;
  trial_used?: boolean;
  trial_eligible?: boolean;
  days_remaining?: number;
  key_preview?: string;
  purchase_url: string;
  error?: string;
};
export type ThreatEvent = {
  id: number;
  ts: number;
  domain: string;
  apex: string;
  client: string;
  kind: "dga" | "tunneling" | "phishing" | "beacon" | "anomaly" | string;
  score: number;
  action: string;
  reasons: string[];
  ai_verdict?: string;
  status: "open" | "resolved" | "dismissed" | string;
};
export type ThreatSummary = {
  open: number;
  auto_blocked: number;
  total_24h: number;
  affected_clients: number;
  by_kind: Record<string, number>;
  mode: "off" | "monitor" | "auto-block";
  ai_provider: string;
  ai_explain_allowed?: boolean;
};
export type ThreatEventsPage = {
  rows: ThreatEvent[];
  total: number;
  page: number;
  limit: number;
};
export type IntelConfig = {
  mode: "off" | "monitor" | "auto-block";
  threshold: number;
  auto_block_threshold: number;
  auto_triage: boolean;
};
export type AIProviderPublic = {
  provider: "disabled" | "ollama" | "gemini" | "openai" | "anthropic";
  base_url: string;
  model: string;
  has_api_key: boolean;
  client_access: "off" | "selected" | "all";
  client_ids: string[];
};
export type IntelConfigResp = {
  intel: IntelConfig;
  ai: AIProviderPublic;
};
export type DomainExplanation = {
  domain: string;
  summary: string;
  vendor: string;
  category: string;
  risk_level: "safe" | "tracker" | "suspicious" | "malicious";
  breakage_risk: "low" | "medium" | "high";
  breakage_note: string;
  recommended_action: "allow" | "block" | "monitor";
  confidence: number;
  cached: boolean;
  provider: string;
};
export type DigestAction = {
  title: string;
  description: string;
  action?: "block" | "allow" | "review";
  domain?: string;
};
export type SecurityDigest = {
  generated_at: number;
  period_hours: number;
  headline: string;
  risk_posture: "low" | "moderate" | "elevated" | "high";
  highlights: string[];
  recommendations: DigestAction[];
  provider: string;
};

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

export const token = () => localStorage.getItem("blocker-token") ?? "";

async function req<T>(url: string, init?: RequestInit): Promise<T> {
  const t = token();
  const r = await fetch(url, {
    credentials: "same-origin",
    headers: { "Content-Type": "application/json", ...(t ? { Authorization: `Bearer ${t}` } : {}) },
    ...init,
  });
  if (!r.ok) {
    let msg = (await r.text()).trim() || r.statusText;
    try {
      const parsed = JSON.parse(msg);
      if (parsed && typeof parsed.error === "string" && parsed.error.trim()) {
        msg = parsed.error.trim();
      }
    } catch {
      // plain text error response
    }
    throw new ApiError(r.status, msg);
  }
  const text = await r.text();
  return (text ? JSON.parse(text) : undefined) as T;
}
const send = (method: string, body?: unknown): RequestInit => ({
  method,
  body: body === undefined ? undefined : JSON.stringify(body),
});

export const api = {
  summary: (h = 24) => req<Summary>(`/api/summary?hours=${h}`),
  top: (status: "all" | "blocked" | "allowed", h = 24) =>
    req<DomainCount[]>(`/api/top?status=${status}&hours=${h}&limit=10`),
  clientStats: (h = 24) => req<ClientStat[]>(`/api/stats/clients?hours=${h}&limit=50`),
  timeline: (h = 24) => req<Bucket[]>(`/api/timeline?hours=${h}`),
  queries: (p: { page: number; limit?: number; search?: string; blocked?: "" | "1" | "0"; client?: string }) =>
    req<QueryPage>(
      `/api/queries?page=${p.page}&limit=${p.limit ?? 25}${p.search ? `&search=${encodeURIComponent(p.search)}` : ""}${p.blocked ? `&blocked=${p.blocked}` : ""}${p.client ? `&client=${encodeURIComponent(p.client)}` : ""}`,
    ),
  queryBreakdown: (p: { hours?: number; search?: string; blocked?: "" | "1" | "0"; client?: string }) =>
    req<QueryBreakdown>(
      `/api/queries/breakdown?hours=${p.hours ?? 24}${p.search ? `&search=${encodeURIComponent(p.search)}` : ""}${p.blocked ? `&blocked=${p.blocked}` : ""}${p.client ? `&client=${encodeURIComponent(p.client)}` : ""}`,
    ),
  blocking: (self: boolean) => req<BlockingState>(`/api/blocking${self ? "?self=1" : ""}`),
  setBlocking: (enabled: boolean, seconds = 0, self = false) =>
    req<BlockingState>("/api/blocking", send("PUT", { enabled, seconds, self })),
  me: () => req<Me>("/api/me"),
  authInfo: () => req<AuthInfo>("/api/auth/info"),
  logout: () => req<void>("/api/auth/logout", send("POST")),
  ssoConfig: () => req<SSOConfigResp>("/api/sso/config"),
  setSSOConfig: (body: SSOConfigUpdate) => req<SSOConfigResp>("/api/sso/config", send("PUT", body)),
  testOIDC: (issuer: string) => req<OIDCTestResp>("/api/sso/test-oidc", send("POST", { issuer })),
  fetchSAMLMetadata: (body: { metadata_url?: string; metadata_xml?: string }) =>
    req<SAMLMetadataResp>("/api/sso/fetch-saml-metadata", send("POST", body)),
  revokeAllSSOSessions: () => req<void>("/api/sso/sessions/revoke-all", send("POST")),
  pending: () => req<Pending[]>("/api/enrollments"),
  approve: (id: string) => req<void>(`/api/enrollments/${id}/approve`, send("POST")),
  deny: (id: string) => req<void>(`/api/enrollments/${id}`, send("DELETE")),
  issueToken: (id: string) => req<{ token: string }>(`/api/clients/${id}/token`, send("POST")),
  setRevoked: (id: string, revoked: boolean) =>
    req<void>(`/api/clients/${id}`, send("PATCH", { revoked })),
  lists: () => req<List[]>("/api/lists"),
  addList: (url: string) => req<void>("/api/lists", send("POST", { url })),
  toggleList: (id: number, enabled: boolean) =>
    req<void>(`/api/lists/${id}`, send("PATCH", { enabled })),
  deleteList: (id: number) => req<void>(`/api/lists/${id}`, send("DELETE")),
  refreshLists: () => req<void>("/api/lists/refresh", send("POST")),
  categories: () => req<Category[]>("/api/categories"),
  setCategory: (id: string, body: CategoryUpdate) =>
    req<Category>(`/api/categories/${encodeURIComponent(id)}`, send("PUT", body)),
  refreshCategories: () => req<void>("/api/categories/refresh", send("POST")),
  services: () => req<BlockedService[]>("/api/services"),
  setService: (
    id: string,
    body: { enabled?: boolean; global?: boolean; group_ids?: string[]; client_ids?: string[] },
  ) => req<BlockedService>(`/api/services/${encodeURIComponent(id)}`, send("PUT", body)),
  safeSearch: () => req<SafeSearchEngine[]>("/api/safesearch"),
  setSafeSearch: (
    id: string,
    body: { enabled?: boolean; mode?: string; global?: boolean; group_ids?: string[]; client_ids?: string[] },
  ) => req<SafeSearchEngine>(`/api/safesearch/${encodeURIComponent(id)}`, send("PUT", body)),
  rules: () => req<Rule[]>("/api/rules"),
  addRule: (r: NewRule) => req<{ id: number }>("/api/rules", send("POST", r)),
  patchRule: (id: number, b: { global?: boolean; add?: string[]; remove?: string[] }) =>
    req<void>(`/api/rules/${id}`, send("PATCH", b)),
  deleteRule: (id: number) => req<void>(`/api/rules/${id}`, send("DELETE")),
  exportFile: async (include: string[]) => {
    const t = token();
    const r = await fetch(`/api/export?include=${include.join(",")}`, {
      headers: t ? { Authorization: `Bearer ${t}` } : {},
    });
    if (!r.ok) throw new Error((await r.text()) || r.statusText);
    const name =
      /filename="([^"]+)"/.exec(r.headers.get("Content-Disposition") ?? "")?.[1] ??
      "blocker-export.json";
    return { blob: await r.blob(), name };
  },
  importDoc: (text: string, dryRun: boolean, include?: string[]) => {
    const qs = new URLSearchParams();
    if (dryRun) qs.set("dry_run", "1");
    if (include && include.length > 0) qs.set("include", include.join(","));
    const q = qs.toString();
    return req<ImportResult>(`/api/import${q ? `?${q}` : ""}`, { method: "POST", body: text });
  },
  importMigrate: async (file: File, dryRun: boolean): Promise<MigrateImportResult> => {
    const t = token();
    const form = new FormData();
    form.append("file", file);
    const r = await fetch(`/api/import/migrate${dryRun ? "?dry_run=1" : ""}`, {
      method: "POST",
      headers: t ? { Authorization: `Bearer ${t}` } : {},
      body: form,
    });
    if (!r.ok) {
      const msg = await r.text();
      throw new Error(msg || r.statusText);
    }
    return r.json();
  },
  cacheInfo: (p: { search?: string; type?: string; sort?: string; page?: number; limit?: number } = {}) => {
    const qs = new URLSearchParams();
    if (p.search) qs.set("search", p.search);
    if (p.type && p.type !== "ALL") qs.set("type", p.type);
    if (p.sort) qs.set("sort", p.sort);
    if (p.page) qs.set("page", String(p.page));
    if (p.limit) qs.set("limit", String(p.limit));
    const q = qs.toString();
    return req<CacheSnapshot>(`/api/cache${q ? `?${q}` : ""}`);
  },
  flushCache: () => req<{ removed: number }>("/api/cache/flush", send("POST")),
  clearHost: (domain: string, o: { type?: string; subdomains?: boolean } = {}) =>
    req<{ removed: number }>(
      `/api/cache?domain=${encodeURIComponent(domain)}${o.type ? `&type=${encodeURIComponent(o.type)}` : ""}${o.subdomains ? "&subdomains=1" : ""}`,
      send("DELETE"),
    ),
  debugDomain: (p: { domain: string; client?: string; qtype?: string; resolve?: boolean }) => {
    const qs = new URLSearchParams();
    qs.set("domain", p.domain);
    if (p.client) qs.set("client", p.client);
    if (p.qtype) qs.set("qtype", p.qtype);
    if (p.resolve) qs.set("resolve", "1");
    return req<DebugDomainResult>(`/api/debug/domain?${qs.toString()}`);
  },
  queryRetention: () => req<QueryRetention>("/api/queries/retention"),
  setQueryRetention: (retain_days: number, prune_now = true) =>
    req<QueryRetention>("/api/queries/retention", send("PUT", { retain_days, prune_now })),
  clearQueries: (opts: { scope?: "all"; older_than_days?: number; older_than_hours?: number; before?: string }) => {
    const qs = new URLSearchParams();
    if (opts.scope) qs.set("scope", opts.scope);
    if (opts.older_than_days) qs.set("older_than_days", String(opts.older_than_days));
    if (opts.older_than_hours) qs.set("older_than_hours", String(opts.older_than_hours));
    if (opts.before) qs.set("before", opts.before);
    return req<{ deleted: number }>(`/api/queries?${qs.toString()}`, send("DELETE"));
  },
  upstreams: () => req<UpstreamsConfig>("/api/upstreams"),
  setUpstreams: (upstreams: string[]) =>
    req<UpstreamsConfig>("/api/upstreams", send("PUT", { upstreams })),
  resetUpstreams: () => req<UpstreamsConfig>("/api/upstreams/reset", send("POST")),
  localDNSRecords: () => req<LocalDNSRecord[]>("/api/local-dns/records"),
  addLocalDNSRecord: (rec: Omit<LocalDNSRecord, "id">) =>
    req<LocalDNSRecord>("/api/local-dns/records", send("POST", rec)),
  deleteLocalDNSRecord: (id: string) =>
    req<void>(`/api/local-dns/records/${encodeURIComponent(id)}`, send("DELETE")),
  localDNSConfig: () => req<LocalDNSConfig>("/api/local-dns/config"),
  setLocalDNSConfig: (cfg: LocalDNSConfig) =>
    req<LocalDNSConfig>("/api/local-dns/config", send("PUT", cfg)),
  testLocalDNSForward: (name: string, type = "A") =>
    req<LocalDNSTestResult>("/api/local-dns/test", send("POST", { name, type })),
  encryptedDNS: () => req<EncryptedDNSStatus>("/api/encrypted-dns"),
  alerts: () => req<AlertsListResp>("/api/alerts"),
  createAlert: (w: Omit<AlertWebhook, "id" | "has_token" | "created_at" | "last_sent_at" | "last_error">) =>
    req<AlertWebhook>("/api/alerts", send("POST", w)),
  updateAlert: (
    id: string,
    w: Omit<AlertWebhook, "id" | "has_token" | "created_at" | "last_sent_at" | "last_error"> & {
      clear_token?: boolean;
    },
  ) => req<AlertWebhook>(`/api/alerts/${encodeURIComponent(id)}`, send("PUT", w)),
  deleteAlert: (id: string) => req<void>(`/api/alerts/${encodeURIComponent(id)}`, send("DELETE")),
  testAlert: (id: string) => req<AlertDelivery>(`/api/alerts/${encodeURIComponent(id)}/test`, send("POST")),
  setEncryptedDNS: (cfg: EncryptedDNSConfig) =>
    req<EncryptedDNSStatus>("/api/encrypted-dns", send("PUT", cfg)),
  generateSelfSignedCert: (hostname: string) =>
    req<EncryptedCertInfo>("/api/encrypted-dns/generate-selfsigned", send("POST", { hostname })),
  downloadMobileConfig: async (opts: {
    protocol: "doh" | "dot";
    hostname?: string;
    doh_url?: string;
    name?: string;
    ssids?: string;
    server_ips?: string;
    include_cert?: boolean;
  }) => {
    const qs = new URLSearchParams();
    qs.set("protocol", opts.protocol);
    if (opts.hostname) qs.set("hostname", opts.hostname);
    if (opts.doh_url) qs.set("doh_url", opts.doh_url);
    if (opts.name) qs.set("name", opts.name);
    if (opts.ssids) qs.set("ssids", opts.ssids);
    if (opts.server_ips) qs.set("server_ips", opts.server_ips);
    if (opts.include_cert) qs.set("include_cert", "1");
    const t = token();
    const r = await fetch(`/api/encrypted-dns/mobileconfig?${qs.toString()}`, {
      headers: t ? { Authorization: `Bearer ${t}` } : {},
    });
    if (!r.ok) throw new Error((await r.text()) || r.statusText);
    const filename =
      /filename="([^"]+)"/.exec(r.headers.get("Content-Disposition") ?? "")?.[1] ??
      `blockerd-dns-${opts.protocol}.mobileconfig`;
    return { blob: await r.blob(), filename };
  },
  clients: () => req<Client[]>("/api/clients"),
  discoverClients: (client_id?: string) =>
    req<DiscoveryStats>("/api/clients/discover", send("POST", client_id ? { client_id } : {})),
  createClient: (b: { name: string; ips?: string[] }) =>
    req<Client>("/api/clients", send("POST", b)),
  patchClient: (id: string, b: { name?: string; add_ips?: string[]; remove_ips?: string[] }) =>
    req<void>(`/api/clients/${id}`, send("PATCH", b)),
  setClientBlocking: (id: string, enabled: boolean, seconds = 0) =>
    req<BlockingState>(`/api/clients/${id}/blocking`, send("PUT", { enabled, seconds })),
  deleteClient: (id: string) => req<void>(`/api/clients/${id}`, send("DELETE")),
  groups: () => req<ClientGroup[]>("/api/groups"),
  createGroup: (g: Omit<ClientGroup, "id" | "created_at">) =>
    req<ClientGroup>("/api/groups", send("POST", g)),
  updateGroup: (id: string, g: Omit<ClientGroup, "id" | "created_at">) =>
    req<ClientGroup>(`/api/groups/${encodeURIComponent(id)}`, send("PUT", g)),
  deleteGroup: (id: string) => req<void>(`/api/groups/${encodeURIComponent(id)}`, send("DELETE")),
  schedules: () => req<SchedulesListResp>("/api/schedules"),
  createSchedule: (s: Omit<Schedule, "id" | "created_at" | "active_now">) =>
    req<Schedule>("/api/schedules", send("POST", s)),
  updateSchedule: (id: string, s: Omit<Schedule, "id" | "created_at" | "active_now">) =>
    req<Schedule>(`/api/schedules/${encodeURIComponent(id)}`, send("PUT", s)),
  deleteSchedule: (id: string) =>
    req<void>(`/api/schedules/${encodeURIComponent(id)}`, send("DELETE")),
  license: () => req<LicenseStatus>("/api/license"),
  redeemLicense: (key: string) => req<LicenseStatus>("/api/license/redeem", send("POST", { key })),
  startTrial: (email?: string) =>
    req<LicenseStatus>("/api/license/trial", send("POST", { email: email ?? "" })),
  refreshLicense: () => req<LicenseStatus>("/api/license/refresh", send("POST")),
  removeLicense: () => req<LicenseStatus>("/api/license", send("DELETE")),
  intelSummary: (hours = 24) => req<ThreatSummary>(`/api/intel/summary?hours=${hours}`),
  intelEvents: (p: { page?: number; limit?: number; kind?: string; status?: string; search?: string } = {}) => {
    const qs = new URLSearchParams();
    if (p.page) qs.set("page", String(p.page));
    if (p.limit) qs.set("limit", String(p.limit));
    if (p.kind && p.kind !== "all") qs.set("kind", p.kind);
    if (p.status && p.status !== "all") qs.set("status", p.status);
    if (p.search) qs.set("search", p.search);
    const q = qs.toString();
    return req<ThreatEventsPage>(`/api/intel/events${q ? `?${q}` : ""}`);
  },
  intelAction: (id: number, action: "block" | "allow" | "dismiss") =>
    req<ThreatEvent>(`/api/intel/events/${id}/action`, send("POST", { action })),
  intelConfig: () => req<IntelConfigResp>("/api/intel/config"),
  setIntelConfig: (body: {
    intel?: IntelConfig;
    ai?: {
      provider: string;
      base_url: string;
      model: string;
      api_key?: string;
      client_access?: "off" | "selected" | "all";
      client_ids?: string[];
    };
    clear_api_key?: boolean;
  }) => req<IntelConfigResp>("/api/intel/config", send("PUT", body)),
  testAIProvider: (override?: { provider: string; base_url: string; model: string; api_key?: string }) =>
    req<{ ok: boolean; reply: string }>("/api/intel/test", send("POST", override ?? {})),
  aiExplain: (domain: string, qtype = "A", refresh = false) =>
    req<DomainExplanation>("/api/ai/explain", send("POST", { domain, qtype, refresh })),
  aiDigest: (hours = 24) => req<SecurityDigest>(`/api/ai/digest?hours=${hours}`, send("POST")),
  updateStatus: () => req<UpdateStatus>("/api/update"),
  checkUpdate: () => req<UpdateStatus>("/api/update/check", send("POST")),
  setUpdateCheck: (enabled: boolean) => req<UpdateStatus>("/api/update", send("PUT", { enabled })),
  mcpConfig: () => req<MCPConfigResp>("/api/mcp/config"),
  setMCPConfig: (body: Partial<MCPConfig>) =>
    req<MCPConfigResp>("/api/mcp/config", send("PUT", body)),
  createMCPToken: (body: { name: string; scope: "readonly" | "readwrite"; expires_days: number }) =>
    req<{ token: MCPToken; secret: string }>("/api/mcp/tokens", send("POST", body)),
  deleteMCPToken: (id: string) =>
    req<void>(`/api/mcp/tokens/${encodeURIComponent(id)}`, send("DELETE")),
  mcpAudit: (limit = 100) => req<{ entries: MCPAuditEntry[] }>(`/api/mcp/audit?limit=${limit}`),
  clearMCPAudit: () => req<void>("/api/mcp/audit", send("DELETE")),
};

export interface MCPConfig {
  enabled: boolean;
  allow_writes: boolean;
  rate_limit_rpm: number;
  audit_retention: number;
}

export interface MCPToken {
  id: string;
  name: string;
  prefix: string;
  scope: "readonly" | "readwrite";
  created_at: number;
  last_used_at?: number;
  expires_at?: number;
  expired?: boolean;
}

export interface MCPToolSummary {
  name: string;
  description: string;
  scope: "readonly" | "readwrite";
  category: string;
}

export interface MCPConfigResp {
  config: MCPConfig;
  tokens: MCPToken[];
  tools: MCPToolSummary[];
  endpoint_path: string;
  mode: string;
}

export interface MCPAuditEntry {
  id: number;
  timestamp: number;
  token_id: string;
  token_name: string;
  tool: string;
  scope: string;
  args_brief?: string;
  success: boolean;
  duration_ms: number;
  error?: string;
}
