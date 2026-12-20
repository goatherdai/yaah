import React, { useEffect, useState } from "react";
import ReactDOM from "react-dom/client";
import { Theme } from "@radix-ui/themes";
import App from "./App";
import { GetTheme } from "../bindings/desktopbridge";
import { applyThemeCss, fallbackTheme } from "./lib/theme";
import { ThemeProvider } from "./state/theme";
import type { ThemeInfo } from "./types/theme";
// index.css owns both Tailwind and the layered Radix Themes stylesheet.
import "./index.css";

function Root() {
  const [theme, setTheme] = useState<ThemeInfo>(fallbackTheme);

  useEffect(() => {
    let cancelled = false;
    GetTheme()
      .then((resolved) => {
        if (!cancelled && resolved) {
          setTheme(resolved);
          applyThemeCss(resolved);
        }
      })
      .catch(() => {
        // Missing/illegible config or a failed bridge call: keep the default.
      });
    return () => {
      cancelled = true;
    };
  }, []);

  return (
    <Theme
      appearance={theme.appearance}
      accentColor={theme.accent}
      grayColor={theme.gray}
      radius="medium"
      scaling="100%"
    >
      <ThemeProvider theme={theme}>
        <App />
      </ThemeProvider>
    </Theme>
  );
}

ReactDOM.createRoot(document.getElementById("root") as HTMLElement).render(
  <React.StrictMode>
    <Root />
  </React.StrictMode>,
);
