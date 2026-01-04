export type CPUPoint   = { t: string; v: number };
export type MemPoint   = { t: string; v: number };
export type DiskPoint  = { t: string; mount: string; usedPct: number; usedGB: number; totalGB: number };
export type DiskIOPoint= { t: string; readMBs: number; writeMBs: number };
export type NetPoint   = { t: string; rxKBs: number; txKBs: number };

export type ProcessInfo = {
  pid: number;
  name: string;
  cpuPct: number;
  memMB: number;
};

export type SuggestedAction = {
  kind: string;
  label: string;
  pid?: number;
  hint?: string;
};

export type AIStatus = {
  model: string;
  window: number;
  samples: number;
  minTrain: number;
  trees: number;
  warn: number;
  crit: number;
  lastTrained: string;
  persistPath: string;
};

export type AnomalyEvent = {
  id: string;
  t: string;
  metric: string;
  value: number;
  score: number;
  severity: string;
  reason: string;
  acknowledged: boolean;

  model?: string;
  features?: Record<string, number>;
  suspect?: ProcessInfo;
  suggest?: SuggestedAction;
};

export type Task = {
  id: string;
  name: string;
  everyMinutes: number;
  lastRun: string;
  status: string;
  enabled: boolean;
};

export type LogEntry = { t: string; level: string; msg: string };

const BASE = import.meta.env.VITE_API_URL || "http://localhost:8080";
const KEY  = import.meta.env.VITE_API_KEY || "";

async function req<T>(path: string, init: RequestInit = {}): Promise<T | null> {
  const headers = new Headers(init.headers ?? {});
  if (KEY) headers.set("X-API-Key", KEY);
  if (!headers.has("Content-Type") && init.body) headers.set("Content-Type", "application/json");
  const res = await fetch(`${BASE}${path}`, { ...init, headers });
  if (!res.ok) throw new Error(`${res.status} ${res.statusText}: ${await res.text()}`);
  if (res.status === 204) return null;
  return (await res.json()) as T;
}

export const api = {
  health: () => req<{ status: string; now: string; lastCollectorAt: string }>("/api/health"),

  cpu:    (range = "1h")  =>
    req<{ range: string; points: CPUPoint[]; avg: number; p95: number }>(`/api/metrics/cpu?range=${encodeURIComponent(range)}`),
  mem:    (range = "1h")  =>
    req<{ range: string; points: MemPoint[]; latest: number }>(`/api/metrics/mem?range=${encodeURIComponent(range)}`),
  disk:   (range = "24h") =>
    req<{ range: string; mounts: { mount: string; points: DiskPoint[] }[] }>(`/api/metrics/disk?range=${encodeURIComponent(range)}`),
  diskio: (range = "1h")  =>
    req<{ range: string; points: DiskIOPoint[] }>(`/api/metrics/diskio?range=${encodeURIComponent(range)}`),
  net:    (range = "1h")  =>
    req<{ range: string; points: NetPoint[] }>(`/api/metrics/net?range=${encodeURIComponent(range)}`),

  logs: (q = "") => req<LogEntry[]>(`/api/logs${q ? `?q=${encodeURIComponent(q)}` : ""}`),

  tasks: {
    list:   () => req<Task[]>("/api/tasks"),
    create: (name: string, everyMinutes: number) =>
      req<Task>("/api/tasks", { method: "POST", body: JSON.stringify({ name, everyMinutes }) }),
    runNow: (id: string) => req<{ status: string }>(`/api/tasks/${id}/run`, { method: "POST" }),
    del:    (id: string) => req<null>(`/api/tasks/${id}`, { method: "DELETE" }),
  },

  anomalies: {
    latest: (limit = 50) =>
      req<AnomalyEvent[]>(`/api/anomalies/latest?limit=${encodeURIComponent(String(limit))}`),
    range: (range = "1h") =>
      req<AnomalyEvent[]>(`/api/anomalies?range=${encodeURIComponent(range)}`),
    ack: (id: string) => req<{ status: string }>(`/api/anomalies/ack/${id}`, { method: "POST" }),
  },

  ai: {
    status: () => req<{ status: AIStatus; updatedAt: string }>("/api/ai/status"),
  },

  processes: {
    top: () => req<{ processes: ProcessInfo[]; updatedAt: string }>("/api/processes/top"),
    kill: (pid: number) => req<{ status: string }>(`/api/processes/kill/${encodeURIComponent(String(pid))}`, { method: "POST" }),
  },
};
