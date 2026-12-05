import type { Metadata } from "next";
import { Shell } from "./session";
import "@fontsource/barlow/latin-400.css";
import "@fontsource/barlow/latin-600.css";
import "@fontsource/barlow/latin-700.css";
import "@fontsource/ibm-plex-mono/latin-400.css";
import "./style.css";

export const metadata: Metadata = { title: "EdgeSync · Developer console" };

export default function Layout({ children }: { children: React.ReactNode }) {
  return <html lang="en"><body><Shell>{children}</Shell></body></html>;
}
