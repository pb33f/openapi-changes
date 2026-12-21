// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: Apache-2.0

import { mkdir, mkdtemp, rename, rm } from "node:fs/promises";
import { join } from "node:path";
import { pipeline } from "node:stream/promises";
import { createGunzip } from "node:zlib";
import { unpackTar } from "modern-tar/fs";

/** Install only the expected release executable after the entire archive has been read. */
export async function extractBinary(archive, directory, filename) {
    await mkdir(directory, { recursive: true });
    const staging = await mkdtemp(join(directory, ".install-"));
    try {
        let found = false;
        const output = unpackTar(staging, {
            strict: true,
            fmode: 0o755,
            filter({ name, type, size }) {
                if (name !== filename) return false;
                if (found || type !== "file" || size === 0) {
                    throw new Error(`Invalid release entry for ${filename}`);
                }
                found = true;
                return true;
            },
        });
        await pipeline(archive, createGunzip(), output);
        if (!found) throw new Error(`Release archive is missing ${filename}`);
        await rename(join(staging, filename), join(directory, filename));
    } finally {
        await rm(staging, { recursive: true, force: true });
    }
}
