// Display contract for the yaah config `theme:` selection, resolved by the Go
// bridge and reduced to the Radix Themes props the renderer can honour.

export type RadixAccent =
  | "gray"
  | "gold"
  | "bronze"
  | "brown"
  | "yellow"
  | "amber"
  | "orange"
  | "tomato"
  | "red"
  | "ruby"
  | "crimson"
  | "pink"
  | "plum"
  | "purple"
  | "violet"
  | "iris"
  | "indigo"
  | "blue"
  | "cyan"
  | "teal"
  | "jade"
  | "green"
  | "grass"
  | "lime"
  | "mint"
  | "sky";

export type RadixGray = "auto" | "gray" | "mauve" | "slate" | "sage" | "olive" | "sand";

export interface MarkdownTheme {
  headings: [string, string, string, string, string, string];
  link: string;
  codeFg: string;
  quoteFg: string;
  hr: string;
}

export interface ThemeInfo {
  name: string;
  appearance: "dark" | "light";
  accent: RadixAccent;
  gray: RadixGray;
  headingHex: string;
  surroundBgHex: string;
  conversationBgHex: string;
  conversationFgHex: string;
  surroundFgHex: string;
  secondaryHex: string;
  dimHex: string;
  // Authorable surface/status colours. Empty when the theme omits them, in
  // which case themeCssVars falls back to the derived mixHex values.
  surroundPaneHex: string;
  paneHeaderHex: string;
  surroundPanelHex: string;
  conversationSurfaceHex: string;
  conversationInsetHex: string;
  selectionHex: string;
  statusSuccessHex: string;
  statusDangerHex: string;
  statusInfoHex: string;
  statusWarningHex: string;
  user: string;
  markdown: MarkdownTheme;
  toolColors: Record<string, string>;
  mcpTool: string;
}
