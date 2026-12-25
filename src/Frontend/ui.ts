import { ref } from "vue";

export type ConfirmOptions = {
  title: string;
  message: string;
  confirmText?: string;
  cancelText?: string;
  danger?: boolean;
};

export type ToastItem = {
  id: number;
  kind: "info" | "ok" | "err";
  text: string;
};

export const confirmState = ref<
  (ConfirmOptions & { resolve: (ok: boolean) => void }) | null
>(null);

export const toasts = ref<ToastItem[]>([]);
let nextToastId = 1;

export function confirmDialog(options: ConfirmOptions): Promise<boolean> {
  if (confirmState.value) {
    confirmState.value.resolve(false);
    confirmState.value = null;
  }
  return new Promise((resolve) => {
    confirmState.value = {
      title: options.title,
      message: options.message,
      confirmText: options.confirmText ?? "确定",
      cancelText: options.cancelText ?? "取消",
      danger: options.danger ?? false,
      resolve,
    };
  });
}

export function closeConfirm(ok: boolean) {
  const cur = confirmState.value;
  if (!cur) return;
  confirmState.value = null;
  cur.resolve(ok);
}

export function dismissToast(id: number) {
  toasts.value = toasts.value.filter((t) => t.id !== id);
}

export function pushToast(
  text: string,
  kind: "info" | "ok" | "err" = "info",
) {
  if (!text) return;
  const id = nextToastId++;
  toasts.value = [...toasts.value.slice(-3), { id, kind, text }];
  if (kind !== "err") {
    setTimeout(() => dismissToast(id), 3600);
  }
}

export type ThemeMode = "system" | "light" | "dark";
export type DensityMode = "normal" | "compact";

function readPref(key: string): string {
  try {
    return localStorage.getItem(key) || "";
  } catch {
    return "";
  }
}

function writePref(key: string, value: string) {
  try {
    localStorage.setItem(key, value);
  } catch {
    // 忽略受限环境写入失败
  }
}

const storedTheme = readPref("pm-theme");
export const themeMode = ref<ThemeMode>(
  storedTheme === "light" || storedTheme === "dark" ? storedTheme : "system",
);

const storedDensity = readPref("pm-density");
export const densityMode = ref<DensityMode>(
  storedDensity === "compact" ? "compact" : "normal",
);

export function applyTheme(mode: ThemeMode = themeMode.value) {
  themeMode.value = mode;
  writePref("pm-theme", mode);
  const root = document.documentElement;
  if (mode === "system") root.removeAttribute("data-theme");
  else root.setAttribute("data-theme", mode);
  try { (window as any).go?.main?.Desktop?.SetTheme?.(mode); } catch {}
}

export function cycleTheme() {
  const order: ThemeMode[] = ["system", "light", "dark"];
  applyTheme(order[(order.indexOf(themeMode.value) + 1) % order.length]);
}

export function themeLabel(mode: ThemeMode = themeMode.value): string {
  return mode === "light" ? "浅色" : mode === "dark" ? "深色" : "跟随系统";
}

export function applyDensity(mode: DensityMode = densityMode.value) {
  densityMode.value = mode;
  writePref("pm-density", mode);
  const root = document.documentElement;
  if (mode === "compact") root.setAttribute("data-density", "compact");
  else root.removeAttribute("data-density");
}

export const closeToTray = ref<boolean>(readPref("pm-close-to-tray") === "1");

export function applyCloseToTray(enabled: boolean = closeToTray.value) {
  closeToTray.value = enabled;
  writePref("pm-close-to-tray", enabled ? "1" : "0");
  try { (window as any).go?.main?.Desktop?.SetCloseToTray?.(enabled); } catch {}
}