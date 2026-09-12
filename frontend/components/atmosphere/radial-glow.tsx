export function RadialGlow() {
  return (
    <div
      aria-hidden="true"
      className="pointer-events-none absolute inset-x-0 top-0 -z-10 h-[560px]"
      style={{
        background:
          "radial-gradient(600px circle at 20% 10%, oklch(0.68 0.16 45 / 0.07), transparent 70%)",
      }}
    />
  );
}
