import { ref } from "vue";

type Desktop = {
  State(): Promise<any>;
  List(): Promise<any>;
  Command(raw: string): Promise<any>;
};

const host = window as Window & { go?: { main?: { Desktop?: Desktop } } };

export const desktop = true;
export const state = ref<any>();
export const paired = ref(true);

export async function api(path: string, body?: any, signal?: AbortSignal) {
  const bridge = host.go?.main?.Desktop;
  if (!bridge) throw Error("桌面组件未加载，请重新启动程序");
  signal?.throwIfAborted();
  try {
    let result;
    if (path === "state") result = await bridge.State();
    else if (path === "proxies" && body?.op === "list") result = await bridge.List();
    else if (path === "initialize") result = await bridge.Command(JSON.stringify({ op: "initialize" }));
    else if (path === "proxies") result = await bridge.Command(JSON.stringify(body));
    else throw Error("不支持的桌面操作");
    signal?.throwIfAborted();
    return result;
  } catch (error) {
    throw error instanceof Error ? error : Error(typeof error === "string" ? error : "桌面调用失败");
  }
}

export async function sync() {
  state.value = await api("state");
  paired.value = true;
}