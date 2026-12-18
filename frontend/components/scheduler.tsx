"use client";

import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { ArrowDownUp, Bell, CalendarDays, CheckCircle2, ChevronRight, Clock3, Layers3, LogOut, MapPin, Plus, RefreshCw, Settings2, Ticket, UsersRound } from "lucide-react";
import { AuthScreen, Brand, EditorFields, Field, type Editor } from "@/components/forms";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { api, ApiError, paged, type AuditEvent, type Booking, type Notice, type Room, type Round, type Session, type Slot, type WaitEntry } from "@/lib/api";

const tabs = [
  { id: "schedule", label: "Schedule", icon: CalendarDays },
  { id: "bookings", label: "My bookings", icon: Ticket },
  { id: "waitlist", label: "Waitlist", icon: Layers3 },
  { id: "notifications", label: "Notifications", icon: Bell },
  { id: "organizer", label: "Organizer", icon: Settings2 },
] as const;
type Tab = typeof tabs[number]["id"];
type Snapshot = { rounds: Round[]; rooms: Room[]; bookings: Booking[]; waits: WaitEntry[]; slots: Slot[] };
type Prompt =
  | { kind: "book" | "join" | "move" | "cancel-slot"; slot: Slot }
  | { kind: "cancel"; booking: Booking }
  | { kind: "leave"; entry: WaitEntry };
const empty: Snapshot = { rounds: [], rooms: [], bookings: [], waits: [], slots: [] };
const sessionKey = "slotboard.session";
const descriptions: Record<Tab, [string, string]> = {
  schedule: ["Presentation schedule", "Browse rounds and find a time for your presentation."],
  bookings: ["My bookings", "Review or cancel your presentation reservations."],
  waitlist: ["Waitlist", "Follow your queue positions and automatic moves."],
  notifications: ["Notifications", "Review updates to your reservations and waitlist entries."],
  organizer: ["Organizer workspace", "Create rooms, build schedules, and publish presentation rounds."],
};

function readSession(): Session | null {
  try {
    const value = JSON.parse(sessionStorage.getItem(sessionKey) ?? "null");
    return value?.access_token && value?.refresh_token && value?.user?.id ? value : null;
  } catch { return null; }
}

function Badge({ children, tone = "neutral" }: { children: ReactNode; tone?: "neutral" | "green" | "violet" | "amber" }) {
  const tones = { neutral: "bg-slate-100 text-slate-700", green: "bg-emerald-100/80 text-emerald-800", violet: "bg-violet-100 text-violet-800", amber: "bg-amber-100/80 text-amber-900" };
  return <span className={"inline-flex w-fit rounded-full px-2.5 py-1 text-xs font-semibold capitalize " + tones[tone]}>{children}</span>;
}

function Card({ children }: { children: ReactNode }) {
  return <section className="overflow-hidden rounded-2xl border border-slate-200/90 bg-white shadow-[0_2px_8px_#1e163509]">{children}</section>;
}

function Empty({ title, children }: { title: string; children?: ReactNode }) {
  return <div className="px-5 py-12 text-center"><CalendarDays className="mx-auto mb-3 size-8 text-violet-400"/><p className="font-semibold">{title}</p>{children && <div className="mt-1 text-sm text-slate-600">{children}</div>}</div>;
}

function when(value: string, zone?: string, date = true) {
  return new Intl.DateTimeFormat("en", {
    timeZone: zone, ...(date ? { weekday: "short", month: "short", day: "numeric" } : {}),
    hour: "numeric", minute: "2-digit",
  }).format(new Date(value));
}

function range(slot: Slot, zone?: string) {
  return when(slot.starts_at, zone) + " – " + when(slot.ends_at, zone, false);
}

export function Scheduler() {
  const [session, setSession] = useState<Session | null>(null);
  const [hydrated, setHydrated] = useState(false);
  useEffect(() => { setSession(readSession()); setHydrated(true); }, []);
  function assign(value: Session | null) {
    if (value) sessionStorage.setItem(sessionKey, JSON.stringify(value));
    else sessionStorage.removeItem(sessionKey);
    setSession(value);
  }
  if (!hydrated) return <main className="p-8" aria-busy="true">Loading Slotboard…</main>;
  if (!session) return <AuthScreen onSession={assign} />;
  return <Workspace key={session.user.id} session={session} onLogout={() => assign(null)} />;
}

function Workspace({ session, onLogout }: { session: Session; onLogout: () => void }) {
  const [tab, setTab] = useState<Tab>("schedule");
  const [roundID, setRoundID] = useState("");
  const [snapshot, setSnapshot] = useState(empty);
  const [loaded, setLoaded] = useState(false);
  const [filter, setFilter] = useState(false);
  const [reload, setReload] = useState(0);
  const [notice, setNotice] = useState("");
  const [loadError, setLoadError] = useState("");
  const [formError, setFormError] = useState("");
  const [busy, setBusy] = useState(false);
  const [prompt, setPrompt] = useState<Prompt | null>(null);
  const [editor, setEditor] = useState<Editor | null>(null);
  const [notifications, setNotifications] = useState<Notice[]>([]);
  const [events, setEvents] = useState<AuditEvent[]>([]);
  const [roster, setRoster] = useState<Booking[]>([]);
  const [organizerError, setOrganizerError] = useState("");
  const [notificationError, setNotificationError] = useState("");
  const lastRound = useRef("");
  const requestKey = useRef("");
  const token = session.access_token;
  const round = snapshot.rounds.find(item => item.id === roundID);
  const managed = round?.organizer_id === session.user.id;
  const active = snapshot.bookings.filter(item => !item.cancelled_at);
  const activeHere = active.find(item => item.round_id === roundID);
  const waiting = snapshot.waits.filter(item => item.status === "waiting");
  const roundTitle = (id: string) => snapshot.rounds.find(item => item.id === id)?.title ?? "Presentation round";

  useEffect(() => {
    const controller = new AbortController();
    const signal = controller.signal;
    let pending = false;
    async function load() {
      if (pending) return;
      pending = true;
      try {
        const [rounds, rooms, bookings, waits] = await Promise.all([
          paged<Round>("presentation-rounds", token, signal),
          paged<Room>("presentation-rooms", token, signal),
          paged<Booking>("me/presentation-bookings", token, signal),
          paged<WaitEntry>("me/presentation-waitlist", token, signal),
        ]);
        if (signal.aborted) return;
        const selected = rounds.some(item => item.id === roundID) ? roundID
          : rounds.find(item => item.status === "published")?.id ?? rounds[0]?.id ?? "";
        if (selected !== roundID) setRoundID(selected);
        const slots = selected ? await paged<Slot>("presentation-rounds/" + selected + "/slots", token, signal) : [];
        if (signal.aborted) return;
        lastRound.current = selected;
        setSnapshot({ rounds, rooms, bookings, waits, slots });
        setLoaded(true);
        setLoadError("");

        if (tab === "notifications") {
          try {
            const page = await api<{ items: Notice[] }>("notifications", { token, signal });
            if (!signal.aborted) { setNotifications(page.items); setNotificationError(""); }
          } catch (error) {
            if (!signal.aborted) setNotificationError(error instanceof Error ? error.message : "Could not load notifications.");
          }
        }
        if (tab === "organizer" && rounds.some(item => item.id === selected && item.organizer_id === session.user.id)) {
          try {
            const [history, attendees] = await Promise.all([
              paged<AuditEvent>("presentation-rounds/" + selected + "/events", token, signal),
              paged<Booking>("presentation-rounds/" + selected + "/bookings", token, signal),
            ]);
            if (!signal.aborted) { setEvents(history); setRoster(attendees); setOrganizerError(""); }
          } catch (error) {
            if (!signal.aborted) setOrganizerError(error instanceof Error ? error.message : "Could not load organizer data.");
          }
        }
      } catch (error) {
        if (!signal.aborted) setLoadError(error instanceof ApiError && error.status === 401
          ? "Your session has expired. Sign out and sign in again." : error instanceof Error ? error.message : "Could not load the schedule.");
      } finally { pending = false; }
    }
    void load();
    const interval = window.setInterval(() => { if (!document.hidden) void load(); }, 12000);
    const refreshVisible = () => { if (!document.hidden) void load(); };
    document.addEventListener("visibilitychange", refreshVisible);
    return () => { window.clearInterval(interval); document.removeEventListener("visibilitychange", refreshVisible); controller.abort(); };
  }, [roundID, reload, tab, token, session.user.id]);

  function selectRound(id: string) {
    setRoundID(id);
    setEvents([]);
    setRoster([]);
    setOrganizerError("");
  }

  function showEditor(next: Editor) { setFormError(""); setEditor(next); }
  function showPrompt(next: Prompt) { setFormError(""); requestKey.current = crypto.randomUUID(); setPrompt(next); }

  async function mutate(next: () => Promise<unknown>, message: string, inDialog = true) {
    setBusy(true);
    setFormError("");
    setNotice("");
    try {
      await next();
      setEditor(null);
      setPrompt(null);
      setNotice(message);
      setReload(value => value + 1);
    } catch (error) {
      const detail = error instanceof Error ? error.message : "The action failed.";
      if (inDialog) setFormError(detail);
      else setLoadError(detail);
    } finally { setBusy(false); }
  }

  function saveEditor(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!editor) return;
    const values = Object.fromEntries(new FormData(event.currentTarget));
    void mutate(async () => {
      if (editor.kind === "room") return api("presentation-rooms", { token, method: "POST", data: values });
      for (const field of ["booking_opens_at", "booking_closes_at", "cancellation_deadline", "reschedule_deadline", "starts_at", "ends_at"]) {
        if (values[field]) values[field] = new Date(String(values[field])).toISOString();
      }
      if (editor.kind === "round") {
        const created = await api<Round>("presentation-rounds", { token, method: "POST", data: values });
        selectRound(created.id);
        return created;
      }
      if (editor.kind === "edit-slot") return api("presentation-slots/" + editor.slot.id, { token, method: "PATCH", data: values });
      return api("presentation-rounds/" + roundID + "/slots/generate", {
        token, method: "POST", data: { ...values, duration_minutes: Number(values.duration_minutes) },
      });
    }, editor.kind === "slots" ? "Presentation slots added." : "Changes saved.");
  }

  function confirm(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!prompt) return;
    const form = new FormData(event.currentTarget);
    const key = requestKey.current;
    const options = { token, method: "POST" };
    switch (prompt.kind) {
      case "book":
        return void mutate(() => api("presentation-slots/" + prompt.slot.id + "/bookings", { ...options, key }), "Your slot is booked.");
      case "join":
        return void mutate(() => api("presentation-slots/" + prompt.slot.id + "/waitlist", {
          ...options, data: { auto_promote: true, ...(activeHere ? { source_booking_id: activeHere.id } : {}) },
        }), activeHere ? "Added to the waitlist. Your current booking stays active until a move is confirmed." : "Added to the waitlist.");
      case "move":
        if (activeHere) return void mutate(() => api("presentation-bookings/" + activeHere.id + "/reschedule", {
          ...options, key, data: { slot_id: prompt.slot.id },
        }), "Your booking was moved.");
        return;
      case "cancel":
        return void mutate(() => api("presentation-bookings/" + prompt.booking.id + "/cancel", options), "Your booking was cancelled.");
      case "cancel-slot":
        return void mutate(() => api("presentation-slots/" + prompt.slot.id + "/cancel", {
          ...options, data: { reason: form.get("reason") },
        }), "The slot was cancelled.");
      case "leave":
        return void mutate(() => api("presentation-waitlist/" + prompt.entry.id, { token, method: "DELETE" }), "You left the waitlist.");
    }
  }

  function signOut() {
    void api("auth/logout", { token, method: "POST", data: { refresh_token: session.refresh_token } }).catch(() => undefined);
    onLogout();
  }

  const slots = lastRound.current === roundID ? snapshot.slots : [];
  const shown = filter ? slots.filter(item => item.available).filter(item => item.id !== activeHere?.slot_id) : slots;
  const availableCount = slots.filter(item => item.available).length;
  const windowOpen = !!round && round.status === "published" && Date.now() >= Date.parse(round.booking_opens_at) && Date.now() < Date.parse(round.booking_closes_at);
  const movingAllowed = !!round && Date.now() < Date.parse(round.reschedule_deadline);
  const tabsTitle = descriptions[tab];

  function slotAction(slot: Slot) {
    if (slot.id === activeHere?.slot_id) return <Badge tone="violet">Your booking</Badge>;
    const existing = waiting.find(item => item.slot_id === slot.id);
    if (existing) return <Button variant="outline" onClick={() => showPrompt({ kind: "leave", entry: existing })}>Leave waitlist</Button>;
    if (slot.cancelled_at || !round || Date.parse(slot.starts_at) <= Date.now()) return null;
    if (slot.available) return <Button disabled={busy || (Boolean(activeHere) && !movingAllowed)} onClick={() => showPrompt({ kind: activeHere ? "move" : "book", slot })}>{activeHere ? "Move booking" : "Book slot"}</Button>;
    if (windowOpen && (!activeHere || movingAllowed)) return <Button variant="outline" disabled={busy || waiting.some(item => item.round_id === roundID)} onClick={() => showPrompt({ kind: "join", slot })}>Join waitlist</Button>;
    return null;
  }

  return <div className="min-h-dvh lg:grid lg:grid-cols-[244px_1fr]">
    <aside className="flex flex-col bg-[#201646] px-4 py-5 text-white lg:sticky lg:top-0 lg:h-dvh lg:px-5 lg:py-7">
      <div className="px-2"><Brand /></div>
      <nav aria-label="Workspace" className="mt-5 flex flex-wrap gap-1 lg:mt-12 lg:grid">
        {tabs.map(({ id, label, icon: Icon }) => <button key={id} onClick={() => { setTab(id); setNotice(""); }} aria-current={tab === id ? "page" : undefined}
          className={"flex items-center gap-2 rounded-xl px-2.5 py-2.5 text-left text-xs font-medium sm:px-3 sm:text-sm lg:px-3.5 " + (tab === id ? "bg-[#49347e] text-white" : "text-violet-100 hover:bg-white/10")}>
          <Icon size={17} /> {label} {tab === id && <ChevronRight className="ml-auto hidden size-4 lg:block" />}
        </button>)}
      </nav>
      <div className="mt-4 flex items-center gap-3 border-t border-white/15 pt-4 lg:mt-auto">
        <span className="grid size-9 shrink-0 place-items-center rounded-full bg-violet-200 font-semibold text-violet-950">{session.user.name.slice(0, 1).toUpperCase()}</span>
        <div className="min-w-0 flex-1"><p className="truncate text-sm font-semibold">{session.user.name}</p><p className="truncate text-xs text-violet-200">{session.user.email}</p></div>
        <button className="rounded-lg p-2 hover:bg-white/10" aria-label="Sign out" title="Sign out" onClick={signOut}><LogOut size={17} /></button>
      </div>
    </aside>
    <main className="mx-auto w-full max-w-[1370px] min-w-0 px-4 py-7 sm:px-8 lg:px-10 lg:py-9">
      <header className="mb-7 flex flex-wrap items-start justify-between gap-4">
        <div><h1 className="text-3xl font-bold tracking-[-.045em] sm:text-[2.4rem]">{tabsTitle[0]}</h1><p className="mt-1 text-sm text-slate-600">{tabsTitle[1]}</p></div>
        <Button variant="outline" onClick={() => setReload(value => value + 1)}><RefreshCw /> Refresh</Button>
      </header>
      {notice && <p role="status" className="mb-4 flex items-center gap-2 rounded-xl border border-emerald-200 bg-emerald-50 p-3 text-sm text-emerald-900"><CheckCircle2 size={17} />{notice}</p>}
      {loadError && <p role="alert" className="mb-4 rounded-xl border border-red-200 bg-red-50 p-3 text-sm text-red-900">{loadError}</p>}
      {!loaded && !loadError && <p aria-live="polite" className="rounded-xl border bg-white p-5 text-sm text-slate-600">Loading your workspace…</p>}

      {(tab === "schedule" || tab === "organizer") && loaded && <>
        {tab === "schedule" && <div className="mb-6 grid grid-cols-1 gap-3 sm:grid-cols-3">
          {[[CalendarDays, availableCount, "Available in this round"], [Ticket, active.length, "Active bookings"], [Layers3, waiting.length, "Waitlist entries"]].map(([icon, n, label]) => {
            const Icon = icon as typeof CalendarDays;
            return <div key={String(label)} className="flex items-center gap-4 rounded-2xl border border-slate-200/90 bg-white p-4 shadow-[0_2px_8px_#1e163509]">
              <span className="rounded-xl bg-violet-100 p-3 text-violet-800"><Icon size={19} /></span>
              <div><p className="text-xl font-bold">{String(n)}</p><p className="text-xs text-slate-600">{String(label)}</p></div>
            </div>;
          })}
        </div>}
        {tab === "organizer" && <div className="mb-5 flex flex-wrap gap-2">
          <Button onClick={() => showEditor({ kind: "round" })}><Plus /> New round</Button>
          <Button variant="outline" onClick={() => showEditor({ kind: "room" })}><Plus /> New room</Button>
          {managed && <Button variant="outline" disabled={snapshot.rooms.length === 0} onClick={() => showEditor({ kind: "slots" })}><Plus /> Generate slots</Button>}
        </div>}
        {tab === "organizer" && !managed && <p className="mb-5 rounded-xl border border-violet-200 bg-violet-50 p-4 text-sm text-violet-950">
          Schedule management requires organizer access. Grant it locally with <code className="break-all font-mono text-xs">docker compose exec api ./presentation-organizer -email {session.user.email}</code>.
        </p>}
        <Card>
          <div className="flex flex-wrap items-end justify-between gap-4 border-b border-slate-100 p-5">
            <div className="min-w-0 flex-1">
              <label htmlFor="round-selector" className="mb-1.5 block text-xs font-semibold text-slate-600">Presentation round</label>
              <select id="round-selector" className="max-w-full" value={roundID} onChange={event => selectRound(event.target.value)} disabled={!snapshot.rounds.length}>
                {!snapshot.rounds.length && <option value="">No rounds yet</option>}
                {snapshot.rounds.map(item => <option value={item.id} key={item.id}>{item.title}{item.status !== "published" ? " (draft)" : ""}</option>)}
              </select>
            </div>
            {round && <Badge tone={round.status === "published" ? "green" : "amber"}>{round.status}</Badge>}
            {tab === "organizer" && managed && round?.status === "draft" && <Button disabled={busy || !slots.some(slot => !slot.cancelled_at)} onClick={() => void mutate(() => api("presentation-rounds/" + round.id + "/publish", { token, method: "POST" }), "The round is published.", false)}>Publish round</Button>}
            {tab === "schedule" && <label className="flex items-center gap-2 text-sm text-slate-700"><input className="accent-violet-700" checked={filter} onChange={event => setFilter(event.target.checked)} type="checkbox" /> Available only</label>}
          </div>
          {round && <div className="flex flex-wrap gap-x-5 gap-y-2 bg-[#fbfaff] px-5 py-3 text-xs text-slate-600">
            <span className="flex items-center gap-1.5"><Clock3 size={14} /> {round.timezone}</span>
            <span>Booking {windowOpen ? "open until" : "closes"} {when(round.booking_closes_at, round.timezone)}</span>
            {activeHere && <span className="font-medium text-violet-800">You have a booking in this round</span>}
          </div>}
          {shown.length === 0 ? <Empty title={filter ? "No available slots" : "No presentation slots"}>{snapshot.rounds.length ? "Choose another round or check back later." : "Published rounds appear here when an organizer adds them."}</Empty> :
          <ul className="divide-y divide-slate-100" aria-label="Presentation slots">
            {shown.map(slot => {
              const room = snapshot.rooms.find(item => item.id === slot.room_id);
              const started = Date.parse(slot.starts_at) <= Date.now();
              const status = slot.cancelled_at ? "Cancelled" : started ? "Started" : slot.available ? "Available" : windowOpen ? "Unavailable" : "Booking closed";
              return <li className="flex flex-wrap items-center justify-between gap-3 px-5 py-4" key={slot.id}>
                <div className="flex min-w-0 items-center gap-3">
                  <div className="rounded-xl bg-violet-50 p-2.5 text-violet-700"><CalendarDays size={18}/></div>
                  <div><p className="text-sm font-bold">{range(slot, round?.timezone)}</p><p className="mt-1 flex items-center gap-1 text-xs text-slate-600"><MapPin size={13} /> {room?.name ?? "Presentation room"}{room?.location ? " · " + room.location : ""}</p></div>
                </div>
                <div className="flex flex-wrap items-center gap-2"><Badge tone={slot.available ? "green" : "neutral"}>{status}</Badge>
                  {tab === "schedule" ? slotAction(slot) : managed && !slot.cancelled_at && !started && <>
                    <Button variant="outline" onClick={() => showEditor({ kind: "edit-slot", slot })}>Edit</Button>
                    <Button variant="ghost" onClick={() => showPrompt({ kind: "cancel-slot", slot })}>Cancel slot</Button>
                  </>}
                </div>
              </li>;
            })}
          </ul>}
        </Card>
        {tab === "organizer" && managed && <div className="mt-5">
          <Card><div className="border-b border-slate-100 p-5"><h2 className="flex items-center gap-2 font-bold"><UsersRound size={17} /> Round activity</h2><p className="mt-1 text-sm text-slate-600">{roster.filter(item => !item.cancelled_at).length} active reservations</p></div>
            {organizerError && <p role="alert" className="p-5 text-sm text-red-800">{organizerError}</p>}
            {events.length ? <ul className="divide-y divide-slate-100">{events.slice(0, 15).map(event => <li className="flex justify-between gap-3 px-5 py-3 text-sm" key={event.id}><span className="capitalize">{event.type.replaceAll("_", " ")}</span><span className="text-slate-600">{when(event.created_at, round?.timezone)}</span></li>)}</ul> : <Empty title="No activity yet" />}
          </Card>
        </div>}
      </>}

      {tab === "bookings" && loaded && <Card>
        {snapshot.bookings.length ? <ul className="divide-y divide-slate-100">{snapshot.bookings.map(booking => {
          const slot = slots.find(item => item.id === booking.slot_id);
          const bookedRound = snapshot.rounds.find(item => item.id === booking.round_id);
          return <li key={booking.id} className="flex flex-wrap items-center justify-between gap-3 p-5"><div>
            <p className="font-semibold">{roundTitle(booking.round_id)}</p><p className="mt-1 text-sm text-slate-600">{slot ? range(slot, bookedRound?.timezone) : "Slot " + booking.slot_id}</p>
          </div><div className="flex gap-2"><Badge tone={booking.cancelled_at ? "neutral" : "green"}>{booking.cancelled_at ? "Cancelled" : "Confirmed"}</Badge>
            {!booking.cancelled_at && <Button variant="outline" onClick={() => { selectRound(booking.round_id); setTab("schedule"); }}>View round</Button>}
            {!booking.cancelled_at && bookedRound && Date.now() < Date.parse(bookedRound.cancellation_deadline) && <Button variant="ghost" onClick={() => showPrompt({ kind: "cancel", booking })}>Cancel booking</Button>}
          </div></li>;
        })}</ul> : <Empty title="No bookings yet"><Button variant="ghost" onClick={() => setTab("schedule")}>Browse schedule <ChevronRight /></Button></Empty>}
      </Card>}

      {tab === "waitlist" && loaded && <Card>
        {snapshot.waits.length ? <ul className="divide-y divide-slate-100">{snapshot.waits.map(entry => {
          const slot = slots.find(item => item.id === entry.slot_id);
          return <li key={entry.id} className="flex flex-wrap items-center justify-between gap-3 p-5"><div>
            <p className="font-semibold">{roundTitle(entry.round_id)}</p><p className="mt-1 text-sm text-slate-600">{slot ? range(slot, round?.timezone) : "Slot " + entry.slot_id}</p>
            {entry.status === "waiting" && entry.source_booking_id && <p className="mt-1 text-xs text-violet-800">Automatic move requested</p>}
          </div><div className="flex flex-wrap gap-2"><Badge tone={entry.status === "promoted" ? "green" : entry.status === "waiting" ? "amber" : "neutral"}>{entry.status === "waiting" ? "Position " + (entry.position ?? "–") : entry.status}</Badge>
            {entry.status === "waiting" && <Button variant="outline" onClick={() => showPrompt({ kind: "leave", entry })}>Leave waitlist</Button>}
          </div></li>;
        })}</ul> : <Empty title="No waitlist entries">Join a waitlist from a full slot in the schedule.</Empty>}
      </Card>}

      {tab === "notifications" && loaded && <Card>
        {notificationError ? <p role="alert" className="p-5 text-sm text-red-800">{notificationError}</p> : notifications.length ?
          <ul className="divide-y divide-slate-100">{notifications.map(item => <li className="flex gap-3 p-5" key={item.id}><Bell className="mt-1 size-4 shrink-0 text-violet-700" /><div><p className="font-semibold">{item.title}</p><p className="mt-1 text-sm text-slate-600">{item.body}</p><time className="mt-2 block text-xs text-slate-500">{when(item.created_at)}</time></div></li>)}</ul> :
          <Empty title="No notifications yet">Updates will appear here after booking activity.</Empty>}
      </Card>}

      <Dialog open={Boolean(editor)} onOpenChange={open => { if (!open && !busy) setEditor(null); }}
        title={editor?.kind === "room" ? "Create room" : editor?.kind === "round" ? "Create presentation round" : editor?.kind === "edit-slot" ? "Edit presentation slot" : "Generate presentation slots"}
        description={editor?.kind === "round" ? "Set the booking window and deadlines for a new draft." : "Enter the details below."}>
        {editor && <form className="grid gap-4" onSubmit={saveEditor}>
          <EditorFields editor={editor} rooms={snapshot.rooms} />
          {formError && <p role="alert" className="rounded-lg bg-red-50 p-3 text-sm text-red-800">{formError}</p>}
          <div className="flex justify-end gap-2"><Button variant="outline" disabled={busy} onClick={() => setEditor(null)}>Close</Button><Button disabled={busy} type="submit">{busy ? "Saving…" : "Save"}</Button></div>
        </form>}
      </Dialog>
      <Dialog open={Boolean(prompt)} onOpenChange={open => { if (!open && !busy) setPrompt(null); }}
        title={prompt?.kind === "join" ? "Join waitlist" : prompt?.kind === "book" ? "Confirm booking" : prompt?.kind === "move" ? "Move to this slot" : prompt?.kind === "leave" ? "Leave waitlist" : prompt?.kind === "cancel-slot" ? "Cancel presentation slot" : "Cancel your booking"}
        description={prompt && "slot" in prompt ? range(prompt.slot, round?.timezone) : "Review this action before confirming."}>
        {prompt && <form className="grid gap-4" onSubmit={confirm}>
          {prompt.kind === "join" && <div className="grid gap-3">
            <p className="flex gap-2 text-sm text-slate-700"><ArrowDownUp className="mt-0.5 size-4 shrink-0 text-violet-700" />{activeHere ? "When this slot opens and you reach the front of the queue, your booking moves here and your old slot is released. Until then your current booking remains active." : "When this slot opens and you reach the front of the queue, it will be booked for you automatically."}</p>
            <label className="flex items-start gap-2 text-sm"><input type="checkbox" className="mt-1 accent-violet-700" required /> I agree to automatic promotion.</label>
          </div>}
          {prompt.kind === "cancel" && <p className="text-sm text-slate-700">This releases your slot and may promote the next presenter in the queue.</p>}
          {prompt.kind === "cancel-slot" && <Field label="Cancellation reason"><Input name="reason" required maxLength={500} placeholder="Explain why this slot is being cancelled" /></Field>}
          {formError && <p role="alert" className="rounded-lg bg-red-50 p-3 text-sm text-red-800">{formError}</p>}
          <div className="flex justify-end gap-2"><Button variant="outline" disabled={busy} onClick={() => setPrompt(null)}>Go back</Button>
            <Button type="submit" disabled={busy} variant={prompt.kind.startsWith("cancel") ? "destructive" : "default"}>{busy ? "Working…" : "Confirm"}</Button>
          </div>
        </form>}
      </Dialog>
    </main>
  </div>;
}
