import type { Metadata } from "next";
import "./globals.css";
import { fraunces, ibmPlexMono, instrumentSans } from "@/lib/fonts";
import { TooltipProvider } from "@/components/ui/tooltip";
import { SiteNav } from "@/components/nav/site-nav";

export const metadata: Metadata = {
  title: "Harmony",
  description: "Search 1.1 million tracks by how they actually sound -- tempo, energy, danceability, mood.",
};

export default function RootLayout({ children }: LayoutProps<"/">) {
  return (
    <html
      lang="en"
      className={`${fraunces.variable} ${instrumentSans.variable} ${ibmPlexMono.variable} h-full antialiased`}
    >
      <body className="min-h-full">
        <TooltipProvider delay={200}>
          <div className="flex min-h-full flex-col md:flex-row">
            <SiteNav />
            <main className="flex-1 px-6 py-10 md:px-16 md:py-16">{children}</main>
          </div>
        </TooltipProvider>
      </body>
    </html>
  );
}
