// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { InfoPanel } from "./InfoPanel";

afterEach(cleanup);

describe("InfoPanel usage", () => {
  it("renders cached prompt tokens as a cache-inclusive percentage", () => {
    render(
      <InfoPanel
        workspace={{ id: "ws1", path: "/work/repo", name: "repo" }}
        sessionName="sess"
        busy={false}
        configOptions={[]}
        onConfigChange={() => {}}
        usage={{
          used: 84_000,
          size: 200_000,
          agent: {
            promptTokens: 10,
            promptTokensInclusive: 100,
            completionTokens: 5,
            totalTokens: 15,
            cachedPromptTokens: 90,
          },
          sub: {
            promptTokens: 40,
            promptTokensInclusive: 80,
            completionTokens: 5,
            totalTokens: 45,
            cachedPromptTokens: 32,
          },
        }}
        mcpServers={[]}
        mcpError=""
        subagent={null}
      />,
    );

    expect(screen.getByText("90%")).toBeTruthy();
    expect(screen.getByText("40%")).toBeTruthy();
    expect(screen.queryByText("90")).toBeNull();
    expect(screen.queryByText("32")).toBeNull();
  });

  it("falls back to the raw cached count when the inclusive total is unknown", () => {
    render(
      <InfoPanel
        workspace={{ id: "ws1", path: "/work/repo", name: "repo" }}
        sessionName="sess"
        busy={false}
        configOptions={[]}
        onConfigChange={() => {}}
        usage={{
          used: 84_000,
          size: 200_000,
          agent: {
            promptTokens: 10,
            completionTokens: 5,
            totalTokens: 15,
            cachedPromptTokens: 90,
          },
          sub: {
            promptTokens: 40,
            completionTokens: 5,
            totalTokens: 45,
            cachedPromptTokens: 32,
          },
        }}
        mcpServers={[]}
        mcpError=""
        subagent={null}
      />,
    );

    expect(screen.getByText("90")).toBeTruthy();
    expect(screen.getByText("32")).toBeTruthy();
    expect(screen.queryByText("90%")).toBeNull();
    expect(screen.queryByText("32%")).toBeNull();
  });
});
