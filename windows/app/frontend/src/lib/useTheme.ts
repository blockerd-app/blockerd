import { useState, useEffect, createContext, createElement, useContext, type ReactNode } from "react";

export type BlockerTheme = "midnight" | "aurora" | "sunset" | "neon" | "graphite";

export const BLOCKER_THEMES: {
  id: BlockerTheme;
  name: string;
  bg: [string, string];
  primary: [string, string];
  secondary: [string, string];
}[] = [
  {
    id: "midnight",
    name: "Midnight Sage",
    bg: ["#14161f", "#1b1e2b"],
    primary: ["#d5e4ae", "#c3ccfb"],
    secondary: ["#c3ccfb", "#d5e4ae"],
  },
  {
    id: "aurora",
    name: "Aurora",
    bg: ["#0b1026", "#131b3f"],
    primary: ["#38bdf8", "#34d399"],
    secondary: ["#a78bfa", "#38bdf8"],
  },
  {
    id: "sunset",
    name: "Sunset",
    bg: ["#1f0b1e", "#3a1030"],
    primary: ["#fb7185", "#fbbf24"],
    secondary: ["#f472b6", "#fb7185"],
  },
  {
    id: "neon",
    name: "Neon",
    bg: ["#05070d", "#0a1020"],
    primary: ["#00f5d4", "#00bbf9"],
    secondary: ["#f15bb5", "#9b5de5"],
  },
  {
    id: "graphite",
    name: "Graphite",
    bg: ["#101114", "#1c1e23"],
    primary: ["#e5e7eb", "#9ca3af"],
    secondary: ["#34d399", "#38bdf8"],
  },
];

const VALID = new Set<string>(BLOCKER_THEMES.map((t) => t.id));

type ThemeContextValue = {
  theme: BlockerTheme;
  setTheme: (t: BlockerTheme) => void;
};

const ThemeContext = createContext<ThemeContextValue>({
  theme: "midnight",
  setTheme: () => {},
});

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [theme, setThemeState] = useState<BlockerTheme>(() => {
    const saved = localStorage.getItem("blocker-glass-theme");
    if (saved && VALID.has(saved)) return saved as BlockerTheme;
    return "midnight";
  });

  useEffect(() => {
    document.documentElement.setAttribute("data-theme", theme);
    localStorage.setItem("blocker-glass-theme", theme);
  }, [theme]);

  const setTheme = (t: BlockerTheme) => setThemeState(t);

  return createElement(ThemeContext.Provider, { value: { theme, setTheme } }, children);
}

export function useTheme() {
  return useContext(ThemeContext);
}
