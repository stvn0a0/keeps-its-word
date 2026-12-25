// Usage: CHECK_KEY=... node run.mjs https://keeps-its-word-check.<name>.workers.dev
const [, , url] = process.argv;
const response = await fetch(url, { method: "POST", headers: { "x-check-key": process.env.CHECK_KEY ?? "" } });
if (!response.ok) throw new Error(`${response.status} ${await response.text()}`);
const { run, answers } = await response.json();

let fromCopies = 0, missing = 0, backwards = 0, asked = 0;
for (const { region, city, n, rows, error } of answers) {
  if (error) { console.log(`${region}: ${error}`); continue; }
  console.log(`\n${region} (ran in ${city ?? "?"}), wrote record ${n}`);
  let newest = 0;
  for (const { what, value, from, primary, ms } of rows) {
    asked++;
    if (primary === false) fromCopies++;
    let note = "";
    if (what === "read in session") {
      if (value < n) { missing++; note = "  <- own write missing"; }
      if (value < newest) { backwards++; note = "  <- went back in time"; }
      newest = Math.max(newest, value);
    } else if (what === "read without history" && value < newest) note = "  (older, which is allowed here)";
    console.log(`  ${what.padEnd(21)} newest ${String(value).padStart(4)}  from ${from ?? "?"}${primary ? " (main copy)" : ""}  ${ms ?? ""}${note}`);
  }
}
console.log(`\nRun ${run}: ${fromCopies} of ${asked} answers came from a copy other than the main one.`);
console.log(`Own write missing: ${missing}. Went back in time: ${backwards}.`);
console.log(fromCopies ? "Worldwide copies are answering on this plan." : "No copy answered. Check that read replication is set to auto, wait a few minutes and run again.");
