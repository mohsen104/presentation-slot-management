export type User = { id: string; name: string; email: string };
export type Session = { access_token: string; refresh_token: string; user: User };
export type Round = {
  id: string; organizer_id: string; title: string; timezone: string; status: string;
  booking_opens_at: string; booking_closes_at: string; cancellation_deadline: string; reschedule_deadline: string;
};
export type Room = { id: string; name: string; location: string };
export type Slot = { id: string; round_id: string; room_id: string; starts_at: string; ends_at: string; available: boolean; cancelled_at?: string };
export type Booking = { id: string; round_id: string; user_id: string; slot_id: string; cancelled_at?: string };
export type WaitEntry = { id: string; round_id: string; slot_id: string; user_id: string; status: string; position?: number; source_booking_id?: string };
export type Notice = { id: string; title: string; body: string; created_at: string; read_at: string | null };
export type AuditEvent = { id: string; type: string; slot_id: string; previous_slot_id?: string; created_at: string };

export class ApiError extends Error {
  constructor(public status: number, message: string) { super(message); }
}

export async function api<T>(path: string, options: {
  token?: string; method?: string; data?: unknown; signal?: AbortSignal; key?: string;
} = {}): Promise<T> {
  const headers = new Headers({ Accept: "application/json" });
  if (options.token) headers.set("Authorization", "Bearer " + options.token);
  if (options.key) headers.set("Idempotency-Key", options.key);
  if (options.data !== undefined) headers.set("Content-Type", "application/json");
  const response = await fetch("/backend/" + path, {
    method: options.method ?? "GET", headers,
    body: options.data === undefined ? undefined : JSON.stringify(options.data),
    signal: options.signal, cache: "no-store",
  });
  const result = await response.json().catch(() => null);
  if (!response.ok || result?.success === false) {
    throw new ApiError(response.status, result?.message || "The request failed. Please try again.");
  }
  return result?.data as T;
}

export const listQuery = "?limit=100";
export async function paged<T>(path: string, token: string, signal?: AbortSignal): Promise<T[]> {
  const items: T[] = [];
  for (let offset = 0; ; offset += 100) {
    const page = await api<T[]>(path + listQuery + "&offset=" + offset, { token, signal });
    items.push(...page);
    if (page.length < 100) return items;
  }
}
