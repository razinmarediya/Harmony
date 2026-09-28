"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { cn } from "@/lib/utils";

const NAV_ITEMS = [
  { href: "/", label: "Discover" },
  { href: "/library", label: "My Library" },
  { href: "/moods", label: "Moods" },
] as const;

function isActive(pathname: string, href: string) {
  if (href === "/") return pathname === "/";
  return pathname === href || pathname.startsWith(`${href}/`);
}

export function SiteNav() {
  const pathname = usePathname();

  return (
    <>
      {/* Desktop: narrow left rail, text-only nav, accent marker + underline for the active route. */}
      <nav className="hidden shrink-0 flex-col border-border border-r px-8 py-10 md:flex md:w-56">
        <Link href="/" className="font-display font-bold text-xl uppercase leading-none tracking-widest">
          Harmony
        </Link>
        <ul className="mt-12 flex flex-col gap-4">
          {NAV_ITEMS.map((item) => {
            const active = isActive(pathname, item.href);
            return (
              <li key={item.href} className="relative pl-3">
                {active && (
                  <span className="absolute top-0.5 bottom-0.5 left-0 w-[2px] bg-primary" aria-hidden />
                )}
                <Link
                  href={item.href}
                  className={cn(
                    "text-sm transition-colors",
                    active
                      ? "text-primary underline decoration-primary underline-offset-4"
                      : "text-foreground/80 hover:text-foreground",
                  )}
                >
                  {item.label}
                </Link>
              </li>
            );
          })}
        </ul>
      </nav>

      {/* Mobile: top wordmark + a text-only tab row, no drawer/hamburger. */}
      <div className="flex flex-col border-border border-b px-6 py-5 md:hidden">
        <Link href="/" className="font-display font-bold text-lg uppercase leading-none tracking-widest">
          Harmony
        </Link>
        <ul className="mt-4 flex gap-6">
          {NAV_ITEMS.map((item) => {
            const active = isActive(pathname, item.href);
            return (
              <li key={item.href}>
                <Link
                  href={item.href}
                  className={cn(
                    "text-sm",
                    active
                      ? "text-primary underline decoration-primary underline-offset-4"
                      : "text-foreground/80",
                  )}
                >
                  {item.label}
                </Link>
              </li>
            );
          })}
        </ul>
      </div>
    </>
  );
}
