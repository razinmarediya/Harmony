import { cn } from "@/lib/utils";

interface StatReadoutProps {
  label: string;
  value: string;
  accentClassName?: string;
}

export function StatReadout({ label, value, accentClassName }: StatReadoutProps) {
  return (
    <div className="flex flex-col items-end leading-tight">
      <span className="font-data text-[10px] tracking-widest text-muted-foreground uppercase">
        {label}
      </span>
      <span className={cn("font-data text-sm", accentClassName)}>{value}</span>
    </div>
  );
}
