/// <reference types="vite/client" />
import ts from "typescript";
import { describe, expect, it, vi, beforeEach } from "vitest";
import {
  fetchSnapshot,
  fetchConfig,
  fetchReviewDiff,
  fetchSessionEvents,
  sendControl,
} from "./api";

const mockFetch = vi.fn();
vi.stubGlobal("fetch", mockFetch);

beforeEach(() => {
  mockFetch.mockReset();
});

function jsonResponse(data: unknown, status = 200) {
  return Response.json(data, {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

describe("fetchSnapshot", () => {
  it("fetches and returns snapshot data", async () => {
    const data = { loop_state: "running", sessions: [] };
    mockFetch.mockResolvedValue(jsonResponse(data));

    const result = await fetchSnapshot();
    // normalizeSnapshot fills in missing array fields with defaults.
    expect(result).toMatchObject(data);
    expect(mockFetch).toHaveBeenCalledWith("/api/snapshot", { signal: undefined });
  });

  it("throws on non-OK response", async () => {
    mockFetch.mockResolvedValue(jsonResponse({}, 500));
    await expect(fetchSnapshot()).rejects.toThrow("fetchSnapshot: 500");
  });
});

describe("fetchConfig", () => {
  it("fetches and returns config", async () => {
    const data = { provider: "claude", model: "opus", mode: "supervised", task_types: [] };
    mockFetch.mockResolvedValue(jsonResponse(data));

    const result = await fetchConfig();
    expect(result).toEqual(data);
    expect(mockFetch).toHaveBeenCalledWith("/api/config");
  });

  it("throws on non-OK response", async () => {
    mockFetch.mockResolvedValue(jsonResponse({}, 403));
    await expect(fetchConfig()).rejects.toThrow("fetchConfig: 403");
  });
});

describe("fetchSessionEvents", () => {
  it("fetches same-origin session events and encodes the session id", async () => {
    mockFetch.mockResolvedValue(jsonResponse([]));
    await fetchSessionEvents("sess/1", "evt-2");
    expect(mockFetch).toHaveBeenCalledWith("/api/sessions/sess%2F1/events?after=evt-2", {
      signal: undefined,
    });
  });

  it("keeps path traversal in the session id inside the session segment", async () => {
    mockFetch.mockResolvedValue(jsonResponse([]));
    await fetchSessionEvents("../config");
    expect(mockFetch).toHaveBeenCalledWith("/api/sessions/..%2Fconfig/events", {
      signal: undefined,
    });
  });
});

// Static guard for the SSRF rule: every fetch() in api.ts must start from a
// literal same-origin path, never from a variable that could hold any URL.
describe("api.ts fetch call sites", () => {
  function isSameOriginPathArgument(node: ts.Expression | undefined): boolean {
    if (!node) {
      return false;
    }
    let head: string | undefined;
    if (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node)) {
      head = node.text;
    } else if (ts.isTemplateExpression(node)) {
      head = node.head.text;
    }
    return head !== undefined && head.startsWith("/") && !head.startsWith("//");
  }

  it("passes only literal same-origin paths to fetch()", () => {
    const apiSources = import.meta.glob("./api.ts", {
      query: "?raw",
      import: "default",
      eager: true,
    });
    const apiSource = apiSources["./api.ts"] as string;
    const file = ts.createSourceFile("api.ts", apiSource, ts.ScriptTarget.ES2022, true);
    const offenders: string[] = [];
    let fetchCalls = 0;

    const visit = (node: ts.Node): void => {
      if (
        ts.isCallExpression(node) &&
        ts.isIdentifier(node.expression) &&
        node.expression.text === "fetch"
      ) {
        fetchCalls += 1;
        if (!isSameOriginPathArgument(node.arguments[0])) {
          const line = file.getLineAndCharacterOfPosition(node.getStart(file)).line + 1;
          offenders.push(`api.ts:${line}`);
        }
      }
      ts.forEachChild(node, visit);
    };
    visit(file);

    expect(fetchCalls).toBeGreaterThan(0);
    expect(offenders).toEqual([]);
  });
});

describe("fetchReviewDiff", () => {
  it("fetches diff for a review", async () => {
    const data = { diff: "--- a/file\n+++ b/file", stat: "1 file changed" };
    mockFetch.mockResolvedValue(jsonResponse(data));

    const result = await fetchReviewDiff("order-1");
    expect(result).toEqual(data);
    expect(mockFetch).toHaveBeenCalledWith("/api/reviews/order-1/diff");
  });

  it("encodes the review id", async () => {
    mockFetch.mockResolvedValue(jsonResponse({ diff: "", stat: "" }));
    await fetchReviewDiff("order/1");
    expect(mockFetch).toHaveBeenCalledWith("/api/reviews/order%2F1/diff");
  });
});

describe("sendControl", () => {
  it("sends a control command via POST", async () => {
    const ack = { id: "1", action: "pause", status: "ok", at: "2025-01-01T00:00:00Z" };
    mockFetch.mockResolvedValue(jsonResponse(ack));

    const result = await sendControl({ action: "pause" });
    expect(result).toEqual(ack);
    expect(mockFetch).toHaveBeenCalledWith("/api/control", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ action: "pause" }),
    });
  });

  it("throws on non-OK response", async () => {
    mockFetch.mockResolvedValue(jsonResponse({}, 400));
    await expect(sendControl({ action: "pause" })).rejects.toThrow("sendControl: 400");
  });
});
