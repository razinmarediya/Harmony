import type { Metadata } from "next";
import "./globals.css";
import { fraunces, ibmPlexMono, instrumentSans } from "@/lib/fonts";
import { TooltipProvider } from "@/components/ui/tooltip";
import { GrainOverlay } from "@/components/atmosphere/grain-overlay";

export const metadata: Metadata = {
  title: "Harmony",
  description: "Find your next favorite track by sound, not popularity.",
};

export default function RootLayout({ children }: LayoutProps<"/">) {
  return (
    <html
      lang="en"
      className={`dark ${fraunces.variable} ${instrumentSans.variable} ${ibmPlexMono.variable} h-full antialiased`}
    >
      <body className="min-h-full">
        <TooltipProvider delay={200}>
          <GrainOverlay />
          {children}
        </TooltipProvider>
      </body>
    </html>
  );
}
