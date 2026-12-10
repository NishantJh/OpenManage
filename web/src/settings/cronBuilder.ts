// Schedule builder for Settings > Scheduled tasks. The form is turned into five numeric cron
// fields (minute hour day month weekday) and back. A schedule the form cannot show is "custom".
// Times are the device's clock, not the browser's.

export type Frequency = "minutes" | "hourly" | "daily" | "weekly" | "monthly" | "custom";

export type ScheduleForm = {
  freq: Frequency;
  every: number; // minutes between runs, 1-59
  minute: number; // minute past the hour for hourly
  time: string; // HH:MM
  days: number[]; // weekdays, 0 = Sunday
  dom: number; // day of the month, 1-28
  custom: string;
};

export const weekdayNames = [
  "Sunday",
  "Monday",
  "Tuesday",
  "Wednesday",
  "Thursday",
  "Friday",
  "Saturday",
];

export const defaultSchedule: ScheduleForm = {
  freq: "daily",
  every: 15,
  minute: 0,
  time: "03:00",
  days: [1],
  dom: 1,
  custom: "0 3 * * *",
};

const pad = (n: number) => String(n).padStart(2, "0");

function splitTime(time: string): [number, number] {
  const m = /^(\d{1,2}):(\d{2})$/.exec(time);
  if (!m) return [3, 0];
  return [Math.min(23, Number(m[1])), Math.min(59, Number(m[2]))];
}

export function buildCron(f: ScheduleForm): string {
  const [h, m] = splitTime(f.time);
  switch (f.freq) {
    case "minutes":
      return `*/${Math.max(1, Math.min(59, Math.round(f.every)))} * * * *`;
    case "hourly":
      return `${Math.max(0, Math.min(59, Math.round(f.minute)))} * * * *`;
    case "daily":
      return `${m} ${h} * * *`;
    case "weekly": {
      const days = [...new Set(f.days)].filter((d) => d >= 0 && d <= 6).sort((a, b) => a - b);
      return `${m} ${h} * * ${days.length ? days.join(",") : "*"}`;
    }
    case "monthly":
      return `${m} ${h} ${Math.max(1, Math.min(28, Math.round(f.dom)))} * *`;
    default:
      return f.custom.trim().split(/\s+/).join(" ");
  }
}

const num = /^\d+$/;

export function parseCron(expr: string): ScheduleForm {
  const f = expr.trim().split(/\s+/);
  const custom: ScheduleForm = { ...defaultSchedule, freq: "custom", custom: f.join(" ") };
  if (f.length !== 5) return custom;
  const [mi, ho, dm, mo, dw] = f;
  if (mo !== "*") return custom;
  const step = /^\*\/(\d+)$/.exec(mi);
  if (
    step &&
    ho === "*" &&
    dm === "*" &&
    dw === "*" &&
    Number(step[1]) >= 1 &&
    Number(step[1]) <= 59
  ) {
    return { ...defaultSchedule, freq: "minutes", every: Number(step[1]), custom: f.join(" ") };
  }
  if (num.test(mi) && ho === "*" && dm === "*" && dw === "*" && Number(mi) <= 59) {
    return { ...defaultSchedule, freq: "hourly", minute: Number(mi), custom: f.join(" ") };
  }
  if (!num.test(mi) || !num.test(ho) || Number(mi) > 59 || Number(ho) > 23) return custom;
  const time = `${pad(Number(ho))}:${pad(Number(mi))}`;
  if (dm === "*" && dw === "*")
    return { ...defaultSchedule, freq: "daily", time, custom: f.join(" ") };
  if (dm === "*" && /^[0-7](,[0-7])*$/.test(dw)) {
    const days = [...new Set(dw.split(",").map((d) => Number(d) % 7))].sort((a, b) => a - b);
    return { ...defaultSchedule, freq: "weekly", time, days, custom: f.join(" ") };
  }
  if (dw === "*" && num.test(dm) && Number(dm) >= 1 && Number(dm) <= 28) {
    return { ...defaultSchedule, freq: "monthly", time, dom: Number(dm), custom: f.join(" ") };
  }
  return custom;
}

function ordinal(n: number): string {
  const s = ["th", "st", "nd", "rd"];
  const v = n % 100;
  return n + (s[(v - 20) % 10] || s[v] || s[0]);
}

function clock12(time: string): string {
  const [h, m] = splitTime(time);
  return `${pad(h)}:${pad(m)}`;
}

// describeCron says a schedule in plain words. A schedule it cannot read is shown as typed.
export function describeCron(expr: string): string {
  const f = parseCron(expr);
  switch (f.freq) {
    case "minutes":
      return f.every === 1 ? "Every minute" : `Every ${f.every} minutes`;
    case "hourly":
      return f.minute === 0 ? "Every hour, on the hour" : `Every hour, at ${f.minute} minutes past`;
    case "daily":
      return `Every day at ${clock12(f.time)}`;
    case "weekly": {
      if (f.days.length === 7) return `Every day at ${clock12(f.time)}`;
      const names = f.days.map((d) => weekdayNames[d]);
      const list =
        names.length > 1
          ? names.slice(0, -1).join(", ") + " and " + names[names.length - 1]
          : names[0];
      return `Every ${list} at ${clock12(f.time)}`;
    }
    case "monthly":
      return `On the ${ordinal(f.dom)} of every month at ${clock12(f.time)}`;
    default:
      return `Custom schedule (${expr})`;
  }
}

// scheduleProblem checks the custom field the same way the server does.
export function scheduleProblem(expr: string): string {
  const f = expr.trim().split(/\s+/);
  if (f.length !== 5) return "A schedule has five parts: minute, hour, day, month and weekday.";
  const bounds = [
    [0, 59],
    [0, 23],
    [1, 31],
    [1, 12],
    [0, 7],
  ];
  for (let i = 0; i < 5; i++) {
    for (const item of f[i].split(",")) {
      const [base, step, extra] = item.split("/");
      if (extra !== undefined || (step !== undefined && !(num.test(step) && Number(step) >= 1)))
        return "A step must be a number from 1.";
      if (base === "*") continue;
      const [lo, hi, more] = base.split("-");
      if (more !== undefined || !num.test(lo) || (hi !== undefined && !num.test(hi)))
        return "Use numbers, ranges like 1-5, lists like 1,3 and steps like */10.";
      const a = Number(lo);
      const b = hi === undefined ? a : Number(hi);
      if (a < bounds[i][0] || b > bounds[i][1] || a > b)
        return "A number in the schedule is out of range.";
    }
  }
  return "";
}
