import { useState, useEffect } from "react";

export type Theme = "light" | "dark";
const EMBED_THEMES = new Set(["aurora", "sunset", "neon", "graphite"]);

function readEmbedTheme(): string | null {
  try {
    const p = new URLSearchParams(window.location.search).get("embedTheme");
    if (p && EMBED_THEMES.has(p)) return p;
  } catch {
    // ignore
  }
  return null;
}

function isMidnightEmbed(): boolean {
  try {
    return new URLSearchParams(window.location.search).get("embedTheme") === "midnight";
  } catch {
    return false;
  }
}

export function useTheme() {
  const [embedTheme, setEmbedTheme] = useState<string | null>(readEmbedTheme);
  const [theme, setTheme] = useState<Theme>(() => {
    if (readEmbedTheme() || isMidnightEmbed()) return "dark";
    const saved = localStorage.getItem("app-theme") as Theme | null;
    if (saved === "light" || saved === "dark") return saved;
    return window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  });

  useEffect(() => {
    const onMessage = (e: MessageEvent) => {
      if (e.data && e.data.type === "blocker-theme") {
        if (EMBED_THEMES.has(e.data.theme)) {
          setEmbedTheme(e.data.theme);
          setTheme("dark");
        } else if (e.data.theme === "midnight" || e.data.theme === "") {
          setEmbedTheme(null);
          setTheme("dark");
        }
      }
    };
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, []);

  useEffect(() => {
    document.documentElement.setAttribute("data-theme", theme);
    if (embedTheme) {
      document.documentElement.setAttribute("data-embed-theme", embedTheme);
    } else {
      document.documentElement.removeAttribute("data-embed-theme");
      localStorage.setItem("app-theme", theme);
    }
  }, [theme, embedTheme]);

  const toggleTheme = () => {
    setEmbedTheme(null);
    setTheme((prev) => (prev === "dark" ? "light" : "dark"));
  };

  return { theme, toggleTheme };
}
