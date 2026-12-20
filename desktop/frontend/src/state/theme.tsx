import { createContext, useContext, type ReactNode } from "react";
import type { ThemeInfo } from "../types/theme";
import { fallbackTheme } from "../lib/theme";

// Resolved-theme access for presentational components that need raw colours
// (tool icons today, role colours later) rather than a Radix Theme prop or a
// CSS custom property. The provider sits inside main.tsx's Radix Theme and
// always supplies a value; the default exists for tests that render a
// component without the provider.
const ThemeContext = createContext<ThemeInfo>(fallbackTheme);

export function ThemeProvider({ theme, children }: { theme: ThemeInfo; children: ReactNode }) {
  return <ThemeContext.Provider value={theme}>{children}</ThemeContext.Provider>;
}

export function useThemeInfo(): ThemeInfo {
  return useContext(ThemeContext);
}
