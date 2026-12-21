// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: Apache-2.0

import assert from "node:assert/strict";
import { mkdtemp, readFile, readdir, rm, stat, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { Readable } from "node:stream";
import test from "node:test";
import { gzipSync } from "node:zlib";
import { packTar } from "modern-tar";
import { extractBinary } from "../npm-install/extract.js";

const file = (name, body) => ({ header: { name, size: Buffer.byteLength(body) }, body });
const release = async (...entries) => gzipSync(await packTar(entries));

async function tempDir(t) {
    const dir = await mkdtemp(join(tmpdir(), "openapi-changes-"));
    t.after(() => rm(dir, { recursive: true, force: true }));
    return dir;
}

for (const name of ["openapi-changes", "openapi-changes.exe"]) {
    test(`install only ${name} and retain the npm launcher`, async t => {
        const dir = await tempDir(t);
        const launcher = join(dir, "openapi-changes.js");
        await writeFile(launcher, "launcher");
        const archive = await release(
            file("LICENSE", "license"),
            file("README.md", "readme"),
            file(name, "executable"),
            file("openapi-changes.js", "other")
        );
        await extractBinary(Readable.from(archive), dir, name);
        assert.deepEqual((await readdir(dir)).sort(), [name, "openapi-changes.js"].sort());
        assert.equal(await readFile(launcher, "utf8"), "launcher");
        assert.equal(await readFile(join(dir, name), "utf8"), "executable");
        if (process.platform !== "win32") assert.ok((await stat(join(dir, name))).mode & 0o100);
    });
}

test("failed installs preserve the previous executable and remove staged files", async t => {
    const dir = await tempDir(t);
    const name = "openapi-changes";
    const binary = file(name, "new");
    await writeFile(join(dir, name), "installed");
    for (const archive of [
        await release(file("README.md", "readme")),
        await release(file(name, "")),
        await release({ header: { name, type: "symlink", linkname: "README.md", size: 0 } }),
        await release(binary, binary),
        (await release(binary)).subarray(0, -4),
        // valid gzip containing a tar header and only the first byte of the executable.
        gzipSync((await packTar([binary])).subarray(0, 513)),
    ]) {
        await assert.rejects(extractBinary(Readable.from(archive), dir, name));
        assert.deepEqual(await readdir(dir), [name]);
        assert.equal(await readFile(join(dir, name), "utf8"), "installed");
    }
});
