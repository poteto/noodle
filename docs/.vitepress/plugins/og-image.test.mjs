import { mkdtemp, writeFile, mkdir } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { describe, it, before, after } from "node:test";
import assert from "node:assert/strict";
import { resolveImageUrl, setAllowedImageRoots } from "./og-image.mjs";

describe("resolveImageUrl", () => {
  let root;
  let outside;

  before(async () => {
    root = await mkdtemp(join(tmpdir(), "og-image-root-"));
    outside = await mkdtemp(join(tmpdir(), "og-image-outside-"));
    await mkdir(join(root, "public"), { recursive: true });
    await writeFile(join(root, "public", "logo.png"), Buffer.from("png-bytes"));
    await writeFile(join(outside, "secret.txt"), Buffer.from("secret"));
    setAllowedImageRoots([root, join(root, "public")]);
  });

  after(() => {
    setAllowedImageRoots([]);
  });

  it("reads a relative image from an allowed root", async () => {
    const buf = await resolveImageUrl("logo.png");
    assert.equal(buf.toString(), "png-bytes");
  });

  it("reads a file URL inside an allowed root", async () => {
    const buf = await resolveImageUrl(pathToFileURL(join(root, "public", "logo.png")).href);
    assert.equal(buf.toString(), "png-bytes");
  });

  it("decodes an image data URL without fetching", async () => {
    const buf = await resolveImageUrl("data:image/png;base64,cG5nLWJ5dGVz");
    assert.equal(buf.toString(), "png-bytes");
  });

  it("rejects remote http(s) URLs", async () => {
    await assert.rejects(
      () => resolveImageUrl("https://example.com/logo.png"),
      /blocked remote image URL/,
    );
    await assert.rejects(
      () => resolveImageUrl("http://127.0.0.1/latest/meta-data"),
      /blocked remote image URL/,
    );
  });

  it("rejects protocol-relative URLs", async () => {
    await assert.rejects(
      () => resolveImageUrl("//169.254.169.254/latest/meta-data"),
      /blocked protocol-relative image URL/,
    );
  });

  it("rejects path traversal outside allowed roots", async () => {
    await assert.rejects(
      () => resolveImageUrl(join(outside, "secret.txt")),
      /blocked image path outside allowed roots/,
    );
    await assert.rejects(
      () => resolveImageUrl("../secret.txt"),
      /not found in allowed roots/,
    );
  });
});
