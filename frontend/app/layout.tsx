import type { Metadata } from "next";
import "./globals.css";

export const metadata: Metadata = {
  title: "Slotboard · Presentation Scheduler",
  description: "Manage presentation schedules, bookings, and waitlists.",
};

export default function Layout({ children }: Readonly<{ children: React.ReactNode }>) {
  return <html lang="en"><body>{children}</body></html>;
}
