"use client";

import * as DialogPrimitive from "@radix-ui/react-dialog";
import { X } from "lucide-react";
import type { ReactNode } from "react";

export function Dialog({ open, onOpenChange, title, description, children }: {
  open: boolean; onOpenChange: (open: boolean) => void; title: string; description: string; children: ReactNode;
}) {
  return <DialogPrimitive.Root open={open} onOpenChange={onOpenChange}>
    <DialogPrimitive.Portal>
      <DialogPrimitive.Overlay className="fixed inset-0 z-30 bg-slate-950/45 backdrop-blur-[2px]" />
      <DialogPrimitive.Content className="fixed left-1/2 top-1/2 z-40 max-h-[90dvh] w-[min(94vw,540px)] -translate-x-1/2 -translate-y-1/2 overflow-auto rounded-2xl border border-slate-200 bg-white p-6 shadow-2xl">
        <DialogPrimitive.Title className="pr-10 text-xl font-bold tracking-tight">{title}</DialogPrimitive.Title>
        <DialogPrimitive.Description className="mt-1 mb-5 text-sm text-slate-600">{description}</DialogPrimitive.Description>
        <DialogPrimitive.Close className="absolute right-4 top-4 rounded-md p-2 text-slate-500 hover:bg-slate-100" aria-label="Close dialog"><X size={17}/></DialogPrimitive.Close>
        {children}
      </DialogPrimitive.Content>
    </DialogPrimitive.Portal>
  </DialogPrimitive.Root>;
}
