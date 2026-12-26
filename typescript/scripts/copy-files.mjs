// Copy DATA_FILES (src/paths.ts) from python/src/camoufox/ into dist/data-files/.
// Runs after tsc, so the list comes from the compiled paths.js.
import * as fs from "node:fs";
import * as path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const PYTHON_DATA = path.resolve(ROOT, "..", "python", "src", "camoufox");
const DATA = path.join(ROOT, "dist", "data-files");

fs.rmSync(DATA, { recursive: true, force: true });
// import() reads the drive letter of an absolute Windows path as a URL scheme.
const { DATA_FILES } = await import(
	pathToFileURL(path.join(ROOT, "dist", "paths.js")).href
);
fs.mkdirSync(DATA, { recursive: true });
for (const name of DATA_FILES) {
	fs.copyFileSync(path.join(PYTHON_DATA, name), path.join(DATA, name));
}
console.log(
	`copied ${DATA_FILES.length} data files from python/src/camoufox -> dist/data-files`,
);
