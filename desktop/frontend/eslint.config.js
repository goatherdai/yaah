import js from "@eslint/js";
import tseslint from "typescript-eslint";
import reactHooks from "eslint-plugin-react-hooks";
import prettier from "eslint-config-prettier";

// Flat config for the desktop frontend. Type-checking is `tsc`'s job (it runs
// in `npm run build`); ESLint covers the rules the compiler cannot see:
// hook ordering/dependencies, stray console output, and accidental `any`.
export default tseslint.config(
  {
    ignores: ["bindings/**", "dist/**", "node_modules/**", "test-results/**", "playwright-report/**", ".scratch/**"],
  },
  js.configs.recommended,
  ...tseslint.configs.recommended,
  {
    files: ["**/*.{ts,tsx}"],
    plugins: { "react-hooks": reactHooks },
    rules: {
      "react-hooks/rules-of-hooks": "error",
      "react-hooks/exhaustive-deps": "warn",
      "@typescript-eslint/no-unused-vars": [
        "error",
        { argsIgnorePattern: "^_", varsIgnorePattern: "^_", caughtErrorsIgnorePattern: "^_" },
      ],
      "@typescript-eslint/no-explicit-any": "warn",
      "no-console": ["warn", { allow: ["error", "warn"] }],
    },
  },
  {
    // Tests and the browser double lean on `any` to stand in for the Wails bridge.
    files: ["**/*.test.ts", "**/*.test.tsx", "e2e/**/*.ts", "src/test/**/*.ts"],
    rules: { "@typescript-eslint/no-explicit-any": "off", "no-console": "off" },
  },
  prettier,
);
