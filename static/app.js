"use strict";

const $ = (id) => document.getElementById(id);
const localZone = Intl.DateTimeFormat().resolvedOptions().timeZone;
const zones = Intl.supportedValuesOf("timeZone");

function load(key, fallback) {
  try { return JSON.parse(localStorage.getItem(key)) ?? fallback; } catch { return fallback; }
}
function save(key, value) {
  try { localStorage.setItem(key, JSON.stringify(value)); } catch { /* storage is off */ }
}

let cities = load("cities", ["America/Los_Angeles", "America/New_York", "Europe/London", "Asia/Tokyo"]);
let hour12 = load("hour12", false);
let correction = 0; // milliseconds to add to this device's clock

const now = () => Date.now() + correction;

// --- Formatting ---

const formatters = new Map();
function format(date, zone, options, locale) {
  const key = JSON.stringify([zone, options, locale]);
  if (!formatters.has(key)) {
    formatters.set(key, new Intl.DateTimeFormat(locale, { timeZone: zone, ...options }));
  }
  return formatters.get(key).format(date);
}

function timeText(date, zone, seconds) {
  const options = { hour: hour12 ? "numeric" : "2-digit", minute: "2-digit", hourCycle: hour12 ? "h12" : "h23" };
  if (seconds) options.second = "2-digit";
  return format(date, zone, options, "en-US");
}

// Shown instead of the city the time zone is named after.
const customNames = { "Europe/Stockholm": "Gothenburg" };
const cityName = (zone) => customNames[zone] ?? zone.split("/").pop().replaceAll("_", " ");

// The zone's wall clock, expressed as if it were UTC, to the second.
function wallClock(date, zone) {
  const text = format(date, zone, {
    year: "numeric", month: "2-digit", day: "2-digit",
    hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23",
  }, "en-US");
  const [month, day, year, h, m, s] = text.match(/\d+/g).map(Number);
  return Date.UTC(year, month - 1, day, h, m, s);
}

function isoWeek(date, zone) {
  const day = new Date(wallClock(date, zone));
  day.setUTCHours(0, 0, 0, 0);
  day.setUTCDate(day.getUTCDate() + 4 - (day.getUTCDay() || 7)); // Thursday of this week
  return Math.ceil(((day - Date.UTC(day.getUTCFullYear(), 0, 1)) / 86400000 + 1) / 7);
}

function difference(date, zone) {
  const there = wallClock(date, zone), here = wallClock(date, localZone);
  const minutes = Math.round((there - here) / 60000);
  const abs = Math.abs(minutes), h = Math.floor(abs / 60), m = abs % 60;
  const amount = [h && `${h} h`, m && `${m} min`].filter(Boolean).join(" ");
  const text = minutes === 0 ? "Same time" : `${amount} ${minutes > 0 ? "ahead" : "behind"}`;
  const days = Math.floor(there / 86400000) - Math.floor(here / 86400000);
  return text + (days > 0 ? ", tomorrow" : days < 0 ? ", yesterday" : "");
}

// --- Display ---

function validZone(zone) {
  try { Intl.DateTimeFormat("en", { timeZone: zone }); return true; } catch { return false; }
}

function mainZone() {
  let zone = "";
  try { zone = decodeURIComponent(location.hash.slice(1)); } catch { /* malformed link */ }
  return zone && validZone(zone) ? zone : localZone;
}

function render() {
  const date = new Date(now()), zone = mainZone();
  const time = timeText(date, zone, true);
  $("clock").textContent = time;
  $("clock").classList.toggle("ampm", hour12);
  document.title = `${time} ${cityName(zone)}`;
  $("place").textContent = cityName(zone);
  const day = format(date, zone, { weekday: "long", year: "numeric", month: "long", day: "numeric" });
  $("date").textContent = `${day}, week ${isoWeek(date, zone)}`;
  $("home").hidden = zone === localZone;
  for (const item of $("cities").children) {
    item.querySelector(".time").textContent = timeText(date, item.dataset.zone, false);
    item.querySelector(".diff").textContent = difference(date, item.dataset.zone);
  }
}

function element(tag, className, text = "") {
  const node = document.createElement(tag);
  node.className = className;
  node.textContent = text;
  return node;
}

function buildCities() {
  $("cities").replaceChildren(...cities.filter(validZone).map((zone) => {
    const item = document.createElement("li");
    item.dataset.zone = zone;
    const pick = element("button", "pick");
    pick.append(element("span", "name", cityName(zone)), element("span", "time"), element("span", "diff"));
    pick.onclick = () => { location.hash = zone; };
    const remove = element("button", "remove", "×");
    remove.ariaLabel = `Remove ${cityName(zone)}`;
    remove.onclick = () => {
      cities = cities.filter((other) => other !== zone);
      save("cities", cities);
      buildCities();
    };
    item.append(pick, remove);
    return item;
  }));
  $("format").textContent = hour12 ? "Use 24-hour" : "Use 12-hour";
  render();
}

let shownSecond;
function update() {
  const second = Math.floor(now() / 1000);
  if (second === shownSecond) return;
  shownSecond = second;
  render();
}

// Checked on every screen refresh, because browsers may run timers late, which
// makes seconds uneven or skips them.
function onFrame() {
  update();
  requestAnimationFrame(onFrame);
}

// --- Synchronization ---

let syncing = false;
async function sync() {
  if (syncing) return;
  syncing = true;
  try {
    let best;
    for (let i = 0; i < 6; i++) {
      const wallStart = Date.now(), start = performance.now();
      const response = await fetch("api/time", { cache: "no-store", signal: AbortSignal.timeout(5000) });
      const trip = performance.now() - start;
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      const reply = await response.json();
      // The quickest round trip gives the tightest estimate.
      if (!best || trip < best.trip) {
        best = { ...reply, trip, correction: reply.now - (wallStart + trip / 2) };
      }
    }
    if (best.synced) {
      correction = best.correction;
      showStatus(best);
    } else {
      setStatus("Waiting for time servers. Showing the last known time.", true);
      setTimeout(sync, 5000);
    }
  } catch {
    setStatus("Can't reach the clock server. Showing the last known time.", true);
  } finally {
    syncing = false;
    update();
  }
}

function setStatus(text, warn, detail = "") {
  $("status").textContent = text;
  $("status").classList.toggle("warn", warn);
  $("status").title = detail;
}

function showStatus({ correction, trip, uncertainty, source }) {
  const error = Math.max(1, Math.ceil(trip / 2 + uncertainty));
  const off = Math.abs(correction);
  const detail = `Accurate to about ±${error} ms, from ${source}`;
  if (off <= Math.max(100, error)) {
    setStatus("Your device's clock is right.", false, detail);
  } else {
    const seconds = (off / 1000).toFixed(1);
    setStatus(`Your device's clock is ${seconds} s ${correction < 0 ? "ahead" : "behind"}.`, true, detail);
  }
}

// --- Events ---

function findZone(text) {
  if (text === "utc") return "UTC";
  if (text === "gothenburg" || text === "göteborg") return "Europe/Stockholm";
  const listed = zones.find((z) => z.toLowerCase() === text)
    ?? zones.find((z) => z.toLowerCase().split("/").pop() === text);
  if (listed) return listed;
  // Browsers accept current names such as Asia/Kolkata but may list only old ones.
  const name = text.replace(/(^|[/_-])[a-z]/g, (c) => c.toUpperCase());
  const regions = ["Africa", "America", "Asia", "Atlantic", "Australia", "Europe", "Indian", "Pacific"];
  return [name, ...regions.map((region) => `${region}/${name}`)].find(validZone);
}

$("add").onsubmit = (event) => {
  event.preventDefault();
  const text = $("zone").value.trim().toLowerCase().replaceAll(" ", "_");
  if (!text) return;
  const zone = findZone(text);
  if (!zone) {
    $("error").textContent = "No time zone by that name. Try the nearest large city.";
    return;
  }
  $("error").textContent = "";
  $("zone").value = "";
  if (!cities.includes(zone)) cities.push(zone);
  save("cities", cities);
  buildCities();
};
$("format").onclick = () => {
  hour12 = !hour12;
  save("hour12", hour12);
  buildCities();
};
$("home").onclick = () => { location.hash = ""; };
addEventListener("hashchange", render);
document.addEventListener("visibilitychange", () => { if (!document.hidden) sync(); });
setInterval(sync, 60000);
setInterval(update, 1000); // keeps the tab title going while the page is hidden

$("zones").append(...zones.map((zone) => new Option("", zone)));
buildCities();
onFrame();
sync();
