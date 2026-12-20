import React, { useEffect, useState } from "react";
import ReactDOM from "react-dom/client";
import { Theme } from "@radix-ui/themes";
import App from "./App";
import { GetTheme } from "../bindings/desktopbridge";
import { applyThemeCss } from "./lib/theme";
import type { ThemeInfo } from "./types/theme";
// index.css owns both Tailwind and the layered Radix Themes stylesheet.
import "./index.css";

const fallbackTheme: ThemeInfo = {
  name: "default",
  appearance: "dark",
  accent: "sky",
  gray: "slate",
  headingHex: "#00ffff",
  surroundBgHex: "#262626",
  conversationBgHex: "#080d18",
  markdown: {
    headings: ["#00ffff", "#00ffff", "#00ffff", "#00ffff", "#00ffff", "#00ffff"],
    link: "#00ffff",
    codeFg: "#cc99ff",
    quoteFg: "#9988bb",
    hr: "#888888",
  },
};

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
      <App />
    </Theme>
  );
}

ReactDOM.createRoot(document.getElementById("root") as HTMLElement).render(
  <React.StrictMode>
    <Root />
  </React.StrictMode>,
);
