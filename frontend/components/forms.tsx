"use client";

import { useState, type FormEvent, type ReactNode } from "react";
import { ArrowRight, CalendarDays, CalendarRange, Clock3, Layers3 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { api, type Room, type Session, type Slot } from "@/lib/api";

export function Field({ label, children }: { label: string; children: ReactNode }) {
  return <label className="grid gap-1.5 text-sm font-medium text-slate-700">{label}{children}</label>;
}

export function AuthScreen({ onSession }: { onSession: (session: Session) => void }) {
  const [register, setRegister] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = Object.fromEntries(new FormData(event.currentTarget));
    setBusy(true);
    setError("");
    try {
      if (register) await api("auth/register", { method: "POST", data: form });
      onSession(await api<Session>("auth/login", { method: "POST", data: { email: form.email, password: form.password } }));
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "Could not sign in.");
    } finally { setBusy(false); }
  }
  return <main className="min-h-dvh bg-[#f7f7fc] p-5 sm:p-8 lg:grid lg:grid-cols-[1.05fr_1fr] lg:gap-10">
    <section className="relative flex min-h-60 flex-col justify-between overflow-hidden rounded-3xl bg-[#201646] px-7 py-8 text-white sm:px-12 lg:min-h-[calc(100dvh-4rem)] lg:py-12">
      <div aria-hidden className="pointer-events-none absolute inset-0 bg-[radial-gradient(ellipse_at_94%_17%,#7251cc_0%,transparent_52%)] opacity-80" />
      <Brand />
      <div className="relative mt-12 max-w-lg lg:mb-10">
        <h1 className="text-4xl font-semibold leading-tight tracking-[-.045em] sm:text-5xl lg:text-6xl">Presentation scheduling, organized.</h1>
        <p className="mt-4 max-w-md text-sm leading-7 text-violet-100 sm:text-base">Publish presentation rounds, reserve a time, and move automatically when a preferred slot opens.</p>
        <div className="mt-8 hidden gap-3 sm:flex">
          {[["Schedule", CalendarDays], ["Book", Clock3], ["Waitlist", Layers3]].map(([label, Icon]) => {
            const FeatureIcon = Icon as typeof CalendarDays;
            return <div key={String(label)} className="flex items-center gap-2 rounded-xl border border-white/15 bg-white/10 px-4 py-3 text-sm"><FeatureIcon size={16} />{String(label)}</div>;
          })}
        </div>
      </div>
      <span className="relative mt-6 hidden text-sm text-violet-200 lg:block">Presentation Slot Management</span>
    </section>
    <section className="mx-auto flex w-full max-w-[410px] flex-col justify-center py-10 lg:py-0">
      <h2 className="text-3xl font-bold tracking-tight">{register ? "Create your account" : "Sign in to Slotboard"}</h2>
      <p className="mt-2 mb-7 text-sm text-slate-600">{register ? "Create a presenter account to start making reservations." : "View available slots and manage your reservations."}</p>
      <form className="grid gap-4" onSubmit={submit}>
        {register && <Field label="Full name"><Input name="name" autoComplete="name" required maxLength={100} /></Field>}
        <Field label="Email address"><Input name="email" type="email" placeholder="you@example.com" autoComplete="email" required maxLength={254} /></Field>
        <Field label="Password"><Input name="password" type="password" autoComplete={register ? "new-password" : "current-password"} minLength={register ? 12 : 1} maxLength={128} required /></Field>
        {register && <p className="-mt-2 text-xs text-slate-600">Use at least 12 characters.</p>}
        {error && <p role="alert" className="rounded-lg bg-red-50 p-3 text-sm text-red-800">{error}</p>}
        <Button type="submit" className="mt-1 h-11" disabled={busy}>{busy ? "Please wait…" : register ? "Create account" : "Sign in"} <ArrowRight /></Button>
      </form>
      <p className="mt-6 text-sm text-slate-600">{register ? "Already have an account?" : "New to Slotboard?"}{" "}
        <button className="font-semibold text-violet-800 hover:underline" disabled={busy} onClick={() => { setError(""); setRegister(!register); }}>{register ? "Sign in" : "Create an account"}</button>
      </p>
    </section>
  </main>;
}

export function Brand() {
  return <div className="relative flex items-center gap-3 font-semibold tracking-tight"><span className="rounded-xl bg-violet-500 p-2.5 text-white"><CalendarRange size={19}/></span><span className="text-lg">Slotboard</span></div>;
}

export type Editor = { kind: "room" | "round" | "slots" } | { kind: "edit-slot"; slot: Slot };

export function localInput(date: Date) {
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
}

export function EditorFields({ editor, rooms }: { editor: Editor; rooms: Room[] }) {
  const [now] = useState(Date.now);
  const hour = (minutes: number) => localInput(new Date(now + minutes * 60000));
  if (editor.kind === "room") return <>
    <Field label="Room name"><Input name="name" placeholder="Room 201" maxLength={120} required /></Field>
    <Field label="Location"><Input name="location" placeholder="Building A" maxLength={200} /></Field>
  </>;
  if (editor.kind === "round") return <>
    <Field label="Round title"><Input name="title" placeholder="Final project presentations" maxLength={200} required /></Field>
    <Field label="Time zone"><Input name="timezone" defaultValue={Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC"} required /></Field>
    <div className="grid gap-3 sm:grid-cols-2">
      <Field label="Booking opens"><Input name="booking_opens_at" type="datetime-local" defaultValue={hour(-5)} required /></Field>
      <Field label="Booking closes"><Input name="booking_closes_at" type="datetime-local" defaultValue={hour(60)} required /></Field>
      <Field label="Cancellation deadline"><Input name="cancellation_deadline" type="datetime-local" defaultValue={hour(90)} required /></Field>
      <Field label="Reschedule deadline"><Input name="reschedule_deadline" type="datetime-local" defaultValue={hour(90)} required /></Field>
    </div>
    <p className="text-xs text-slate-600">Enter times in your device’s local time. Close booking and set both deadlines before the first slot starts.</p>
  </>;
  const slot = editor.kind === "edit-slot" ? editor.slot : undefined;
  return <>
    <Field label="Room"><select name="room_id" defaultValue={slot?.room_id ?? ""} required>
      <option value="" disabled>Choose a room</option>
      {rooms.map(room => <option value={room.id} key={room.id}>{room.name}</option>)}
    </select></Field>
    <div className="grid gap-3 sm:grid-cols-2">
      <Field label="Start time"><Input name="starts_at" type="datetime-local" defaultValue={slot ? localInput(new Date(slot.starts_at)) : hour(120)} required /></Field>
      <Field label="End time"><Input name="ends_at" type="datetime-local" defaultValue={slot ? localInput(new Date(slot.ends_at)) : hour(165)} required /></Field>
    </div>
    {!slot && <Field label="Duration per slot (minutes)"><Input name="duration_minutes" type="number" defaultValue={15} min={1} max={1440} required /></Field>}
    <p className="text-xs text-slate-600">Enter start and end times in your device’s local time.</p>
  </>;
}
