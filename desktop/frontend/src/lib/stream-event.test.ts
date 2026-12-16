import { describe, expect, it } from "vitest";
import { parseStreamEvent } from "./stream-event";

describe("parseStreamEvent", () => {
  it("keeps a string params payload verbatim", () => {
    expect(parseStreamEvent({ method: "session/update", params: "{}" })).toEqual({
      method: "session/update",
      params: "{}",
    });
  });

  it("stringifies an object params payload", () => {
    expect(parseStreamEvent({ method: "session/request_permission", params: { id: 1 } })).toEqual({
      method: "session/request_permission",
      params: '{"id":1}',
    });
  });

  it("rejects non-objects and missing methods", () => {
    expect(parseStreamEvent(null)).toBeNull();
    expect(parseStreamEvent(42)).toBeNull();
    expect(parseStreamEvent({ params: "{}" })).toBeNull();
    expect(parseStreamEvent({ method: "", params: "{}" })).toBeNull();
  });
});
