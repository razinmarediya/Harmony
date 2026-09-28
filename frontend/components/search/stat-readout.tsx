import { cn } from "@/lib/utils";

interface StatReadoutProps {
  label: string;
  value: string;
  /** True only for the #1 ranked row -- every other row's numbers stay
   *  neutral foreground, never the accent. */
  accent?: boolean;
}

export function StatReadout({ label, value, accent }: StatReadoutProps) {
  return (
    <div className="flex flex-col items-end leading-tight">
      <span className="font-data text-[10px] tracking-widest text-muted-foreground uppercase">{label}</span>
      <span className={cn("font-data text-sm", accent ? "text-primary" : "text-foreground")}>{value}</span>
    </div>
  );
}
