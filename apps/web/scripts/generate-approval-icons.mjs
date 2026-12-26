import { mkdir, writeFile } from "node:fs/promises";
import { URL } from "node:url";
import { iconNames } from "lucide-react/dynamic";

// The approval service validates names without shipping the icon data to Go.
const output = new URL(
  "../../../applications/approval/generated/",
  import.meta.url,
);
await mkdir(output, { recursive: true });
await writeFile(
  new URL("lucide.txt", output),
  [...iconNames].sort().join("\n") + "\n",
);
