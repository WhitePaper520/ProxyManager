<script setup lang="ts">
import { h, watch, ref, computed, nextTick, onBeforeUnmount, onMounted } from "vue";
import {
  LayoutDashboard,
  CloudDownload,
  Network,
  Waypoints,
  Route,
  History,
  RefreshCw,
  LogOut,
  Plus,
  ArrowRight,
  Activity,
  FileLock2,
  Power,
  ShieldCheck,
  Settings,
  Sun,
  Moon,
  Monitor,
  Copy,
  Lock,
} from "lucide-vue-next";
import Shared from "./Shared.vue";

import { api, desktop, state, paired, sync } from "./api";
import { confirmDialog, pushToast, themeMode, densityMode, closeToTray, applyTheme, applyDensity, applyCloseToTray, cycleTheme, themeLabel } from "./ui";

const menu = [
  ["运行概览", LayoutDashboard],
  ["订阅与节点", CloudDownload],
  ["分流配置", Route],
  ["设置", Settings],
] as const;

const subTab = ref<"feeds" | "nodes">("feeds");
const setTab = ref<"general" | "backup" | "logs">("general");

const navItems = computed(() => [
  { label: "工作台", start: 0, end: 3 },
  { label: "系统", start: 3, end: 4 },
].map(({label,start,end}) => ({
  type: "group" as const, label, key: label,
  children: menu.slice(start,end).map(([name,icon],i)=>({
    label:name,key:i+start,disabled:!!busy.value || !model.value,
    icon:()=>h(icon,{size:16}),
  })),
})));
const current = ref(0),
  model = ref<any>(),
  busy = ref(""),
  err = ref(""),
  code = ref(""),
  ready = ref(false),
  editor = ref<any>(),
  draft = ref<any>(),
  preview = ref<any>(),
  filter = ref(""),
  pack = ref<File>(),
  timings = ref<Record<string, string>>({}),
  importMode = ref<"replace" | "append">("replace"),
  clashHomeDraft = ref(""),
  overviewTab = ref<"summary" | "connections">("summary"),
  ovProbeLoading = ref(false),
  ovProbes = ref<Record<number, { ok: boolean; ms: number; ip?: string; region?: string; error?: string }>>({}),
  connLoading = ref(false),
  connQuery = ref(""),
  connInbound = ref(""),
  connAuto = ref(false),
  connList = ref<any[]>([]),
  stopped = ref(false);
let connTimer: ReturnType<typeof setInterval> | null = null;
function stopConnTimer() {
  if (connTimer) {
    clearInterval(connTimer);
    connTimer = null;
  }
}
function fmtBytes(n: number): string {
  if (!n || n < 1024) return (n || 0) + " B";
  if (n < 1048576) return (n / 1024).toFixed(1) + " KB";
  return (n / 1048576).toFixed(1) + " MB";
}
function delayTone(ms: number, ok: boolean): string {
  if (!ok || ms < 0) return "danger";
  if (ms < 300) return "ok";
  if (ms < 800) return "warn";
  return "danger";
}
async function checkOverviewPorts() {
  ovProbeLoading.value = true;
  try {
    const res = await api("proxies", { op: "shared-check-all" });
    const next: Record<number, any> = {};
    for (const it of res?.items ?? []) next[it.port] = it;
    ovProbes.value = next;
    pushToast("入口巡检已完成", "ok");
  } catch (e: any) {
    pushToast(e?.message || "入口巡检失败", "err");
  } finally {
    ovProbeLoading.value = false;
  }
}
async function loadConnections() {
  if (state.value?.demo || !state.value?.core?.online) return;
  connLoading.value = true;
  try {
    const res = await api("proxies", { op: "connections" });
    connList.value = res?.items ?? [];
  } catch (e: any) {
    pushToast(e?.message || "读取活跃连接失败", "err");
  } finally {
    connLoading.value = false;
  }
}
async function closeConn(id: string) {
  try {
    await api("proxies", { op: "connection-close", id });
    connList.value = connList.value.filter((c) => c.id !== id);
    pushToast("已断开连接", "ok");
  } catch (e: any) {
    pushToast(e?.message || "断开连接失败", "err");
  }
}
async function quickAddFromConn(kind: "rule" | "app", target: string) {
  stopConnTimer();
  connAuto.value = false;
  navigate(2);
  await nextTick();
  if (kind === "rule") editor.value?.quickAddRule?.(target);
  else editor.value?.quickAddApp?.(target);
}
const connInbounds = computed(() => {
  const s = new Set<string>();
  for (const c of connList.value) {
    const key = c.port ? String(c.port) : c.inbound || "";
    if (key) s.add(key);
  }
  return Array.from(s).sort();
});
const filteredConns = computed(() => {
  const q = connQuery.value.trim().toLowerCase();
  const inb = connInbound.value;
  return connList.value.filter((c) => {
    const ck = c.port ? String(c.port) : c.inbound || "";
    if (inb && ck !== inb) return false;
    if (!q) return true;
    return (
      String(c.host || "").toLowerCase().includes(q) ||
      String(c.process || "").toLowerCase().includes(q) ||
      String(c.rule || "").toLowerCase().includes(q) ||
      String(c.payload || "").toLowerCase().includes(q)
    );
  });
});
watch([current, overviewTab, connAuto], () => {
  stopConnTimer();
  if (current.value === 0 && overviewTab.value === "connections") {
    loadConnections();
    if (connAuto.value && !state.value?.demo && state.value?.core?.online) {
      connTimer = setInterval(loadConnections, 3000);
    }
  }
});
onBeforeUnmount(stopConnTimer);
  

watch(draft, () => { preview.value = null; }, { deep: true });
const demoOnly = computed(() => desktop && state.value?.demo);
const plan = computed(() => model.value?.shared ?? model.value?.imported);
const reservedPorts = computed<number[]>(
  () => state.value?.external ?? state.value?.reserved?.ports ?? [],
);
const nodes = computed(
  () =>
    model.value?.feeds.flatMap((f: any) =>
      f.nodes.map((n: any) => ({ ...n, feed: f.name, id: f.id })),
    ) ?? [],
);
const page = ref(0),
  rows = computed(() =>
    nodes.value.filter((n: any) =>
      [n.name, n.type, n.feed]
        .join(" ")
        .toLowerCase()
        .includes(filter.value.toLowerCase()),
    ),
  );
const count = computed(() => [
  model.value?.feeds.length || 0,
  nodes.value.length,
  plan.value?.groups.length || 0,
  plan.value?.ports.length || 0,
]);
const tallies = computed(
  () =>
    [...(plan.value?.apps ?? []), ...(plan.value?.rules ?? [])].filter(
      (r) => r.enabled,
    ).length,
);
const call = (op: string, body: any = {}) =>
  api("proxies", { op, revision: model.value?.revision || 0, ...body });

function clean() {
  err.value = "";
  pack.value = undefined;
  draft.value = preview.value = undefined;
}

async function leave() {
  if (!(editor.value?.dirty || draft.value)) return true;
  return await confirmDialog({
    title: "放弃未保存的编辑？",
    message: "离开当前页面将丢弃尚未保存的编辑内容。",
    confirmText: "放弃并离开",
    danger: true,
  });
}

async function navigate(i: number) {
  if (busy.value || i === current.value) return;
  if (!(await leave())) return;
  clean();
  current.value = i;
}

async function run(label: string, fn: () => Promise<void>) {
  if (busy.value) return;
  busy.value = label;
  err.value = "";
  try {
    await fn();
  } catch (e: any) {
    err.value = e.message;
    if (paired.value && (!desktop || state.value)) pushToast(e.message, "err");
  } finally {
    busy.value = "";
    ready.value = true;
  }
}

async function refresh() {
  await sync();
  clashHomeDraft.value = state.value?.clashHome || "";
  if (state.value.ready) {
    model.value = await call("list");
  } else model.value = null;
}

function reloadEditor() {
  setTimeout(() => run("重新加载", refresh), 0);
}

async function onRefreshClick() {
  if (busy.value) return;
  if (!(await leave())) return;
  clean();
  run("刷新中", refresh);
}

function login() {
  run("连接中", async () => {
    if (code.value) {
      await api("pair", { code: code.value.trim() });
      code.value = "";
    }
    await refresh();
  });
}

async function copyPath(text: string) {
  try { await navigator.clipboard.writeText(text); pushToast("已复制路径", "ok"); }
  catch { pushToast("复制失败，请手动复制", "err"); }
}
onMounted(() => {
  applyTheme();
  applyDensity();
  applyCloseToTray();
  if (desktop) {
    run("加载桌面数据", refresh);
    return;
  }
  code.value = new URLSearchParams(location.hash.slice(1)).get("pair") || "";
  history.replaceState(null, "", location.pathname);
  login();
});

function init() {
  run("检查本机数据", async () => {
    await api("initialize", {});
    await refresh();
    pushToast("本机资料库已建立", "ok");
  });
}

async function mutate(
  op: string,
  body: any = {},
  question?: { title: string; message: string; danger?: boolean; confirmText?: string },
) {
  if (question && !(await confirmDialog(question))) return;
  run("正在保存", async () => {
    await call(op, body);
    clean();
    await refresh();
    if (op === "restore") current.value = model.value.imported ? 2 : 1;
    pushToast(
      op === "restore"
        ? "导入完成，未修改 Clash。请核对配置后再应用。"
        : "操作已完成",
      "ok",
    );
  });
}

function updateFeed(f:{id:string}){mutate("update",{id:f.id})}
function removeFeed(f:{id:string,name:string}){
  mutate("removeFeed",{id:f.id},{title:"移除该订阅？",message:"将从资料库移除「"+f.name+"」，不会影响 Clash 现有连接。",danger:true,confirmText:"确认移除"})
}
function edit(f?: any) {
  preview.value = null;
  draft.value = {
    id: f?.id || "",
    name: f?.name || "",
    kind: f?.kind || (desktop || state.value.demo ? "file" : "clash"),
    source: "",
    enabled: f?.enabled ?? true,
    hours: f?.hours ?? 0,
    note: f?.note || "",
  };
}

function pickLocal(kind: "pack" | "yaml") {
  if (!desktop || state.value?.demo || state.value?.readOnly) return;
  run("选择文件", async () => {
    // Only the native picker chooses the path. Cancel leaves the draft intact.
    const file = await call(kind === "pack" ? "pick-pack" : "pick-yaml");
    if (!file) return;
    if (kind === "pack") {
      pack.value = new File([file.text], file.name);
    } else {
      preview.value = null;
      draft.value.source = file.text;
      if (!draft.value.name) draft.value.name = file.name.replace(/\.ya?ml$/i, "");
    }
  });
}

async function readYaml(ev: Event) {
  const input = ev.target as HTMLInputElement;
  const f = input.files?.[0];
  if (!f) return;
  if (f.size > 2097152) {
    pushToast("文件过大，上限 2 MB", "err");
    return;
  }
  preview.value = null;
  draft.value.source = await f.text();
  if (!draft.value.name) draft.value.name = f.name.replace(/\.ya?ml$/i, "");
}

function inspect() {
  run("解析节点", async () => {
    preview.value = await call("preview", draft.value);
    pushToast(`解析成功，共 ${preview.value.nodes.length} 个节点`, "ok");
  });
}

function speed(n: any) {
  run("检测出口延迟", async () => {
    const ms = (await call("delay", { id: n.id, node: n.name })).delay;
    timings.value[n.id + n.name] = ms + " ms";
    pushToast(`${n.name}：${ms} ms`, "ok");
  });
}

function backup(node = "") {
  run("导出备份", async () => {
    const res = await call("export", { node });
    if (desktop) { pushToast("备份已保存", "ok"); return; }
    const a = document.createElement("a");
    a.href = URL.createObjectURL(new Blob([res.file]));
    a.download = "ProxyManager-" + Date.now() + ".pm.json";
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 5000);
    pushToast("已导出备份文件", "ok");
  });
}

async function restore() {
  if (!pack.value) return;
  const isReplace = importMode.value === "replace";
  const ok = await confirmDialog({
    title: isReplace ? "确认覆盖同步备份？" : "确认追加合并备份？",
    message: isReplace
      ? "将用备份文件完整替换本机订阅与分流方案（保留本机 Clash 目录与接管状态），不会自动重载 Clash。"
      : "将把备份文件作为新副本追加到本机订阅列表，并生成迁移草稿。",
    confirmText: isReplace ? "确认覆盖同步" : "确认追加导入",
    danger: isReplace,
  });
  if (!ok) return;
  run("导入备份", async () => {
    if (pack.value!.size > 11000000) throw Error("备份文件过大");
    const s = (await pack.value!.text()).trim();
    await call("restore", { source: s, replace: isReplace });
    clean();
    await refresh();
    current.value = model.value.imported ? 2 : 1;
    pushToast(isReplace ? "已同步备份数据，请核对后应用到 Clash" : "已追加副本，请核对订阅和共享草稿", "ok");
  });
}
function saveClashHome() {
  run("保存 Clash 配置目录", async () => {
    await call("set-clash-home", { source: clashHomeDraft.value.trim() });
    await refresh();
    pushToast("Clash 配置目录已更新", "ok");
  });
}

async function logout(stop = false) {
  if (!(await leave())) return;
  if (stop) {
    const ok = await confirmDialog({
      title: "停止本机管理服务？",
      message: "退出管理服务后，Clash 将继续保持运行。",
      confirmText: "停止服务",
      danger: true,
    });
    if (!ok) return;
  }
  run("退出中", async () => {
    await api(stop ? "stop" : "logout", {});
    clean();
    model.value = state.value = null;
    paired.value = false;
    stopped.value = stop;
  });
}
</script>

<template>
  <DesktopFeedback />
  <div v-if="!ready || !paired || (desktop && !state)" class="gate">
    <section>
      <img src="/mark.svg" width="44" />
      <h1>ProxyManager</h1>
      <p v-if="desktop">{{ ready ? "桌面初始化失败" : "正在加载桌面…" }}</p>
      <p v-else-if="!ready">正在连接本机服务…</p>
      <p v-else-if="stopped">本机服务已停止。双击 start.cmd 重新启动。</p>
      <form v-else @submit.prevent="login">
        <p>双击启动程序自动配对，或输入本机终端显示的 8 位一次性配对码。</p>
        <input
          v-model="code"
          placeholder="配对码"
          inputmode="numeric"
          maxlength="8"
        /><button class="primary" :disabled="!!busy">进入控制台</button>
      </form>
      <p v-if="err" class="inline-alert" role="alert" style="margin-top: 12px">
        {{ err }}
      </p>
    </section>
  </div>

  <div v-else class="shell" :class="{ desktop }">
    <aside>
      <div class="brand">
        <img src="/mark.svg" width="28" />
        <span>ProxyManager</span>
      </div>
      <nav v-if="desktop"><component is="NMenu" :options="navItems" :value="current" :indent="12" @update:value="navigate" /></nav>
      <nav v-else>
        <template v-for="([label, icon], i) in menu" :key="label">
          <small
            v-if="i === 0 || i === 3"
            class="group-label"
          >{{
            i === 0 ? "工作台" : "系统"
          }}</small>
          <button
            :class="{ chosen: i === current }"
            :disabled="!!busy || !model"
            @click="navigate(i)"
          >
            <component :is="icon" :size="16" />{{ label }}
          </button>
        </template>
      </nav>

      <div v-if="desktop" class="foot">
        <div class="foot-row" title="关闭窗口不影响 Clash">
          <small>{{ state.version ? "v" + state.version : "桌面版" }}</small>
          <button class="theme-btn" :title="'切换主题：当前' + themeLabel(themeMode)" @click="cycleTheme()">
            <Sun v-if="themeMode === 'light'" :size="13" /><Moon v-else-if="themeMode === 'dark'" :size="13" /><Monitor v-else :size="13" />{{ themeLabel(themeMode) }}
          </button>
        </div>
      </div>
      <div v-else class="foot">
        <div class="foot-row">
          <small>{{ state.demo ? "离线演示" : "本机管理" }} · v1.0.0</small>
          <button class="theme-btn" :title="'切换主题：当前' + themeLabel(themeMode)" @click="cycleTheme()">
            <Sun v-if="themeMode === 'light'" :size="13" /><Moon v-else-if="themeMode === 'dark'" :size="13" /><Monitor v-else :size="13" />{{ themeLabel(themeMode) }}
          </button>
        </div>
        <button :disabled="!!busy" @click="logout()">
          <LogOut :size="15" />退出会话
        </button>
        <button :disabled="!!busy" @click="logout(true)">
          <Power :size="15" />停止管理服务
        </button>
      </div>
    </aside>

    <main>
      <header class="topbar">
        <div class="topbar-left">
          <h1>{{ menu[current][0] }}</h1>
          <span v-if="desktop" class="tag info">{{
            state.demo ? "合成数据 · 仅供查看" : state.readOnly ? "只读模式" : "本地编辑"
          }}</span>
          <span v-if="busy" class="tag">
            <span class="busy-dot"></span>{{ busy }}
          </span>
        </div>
        <div class="topbar-right">
          <span
            class="pill"
            :class="{
              ok: !state.demo && !!state.core?.online,
              info: state.demo || !state.core?.online,
            }"
          >{{
            state.demo
              ? "离线演示"
              : state.core?.online
                ? "Clash 已连接"
                : "Clash 未连接"
          }}</span>
          <component is="NButton" v-if="desktop" size="small" :loading="!!busy" @click="onRefreshClick"><RefreshCw :size="14" style="margin-right:5px"/>刷新</component>
          <button v-else :disabled="!!busy" @click="onRefreshClick">
            <RefreshCw :size="14" />刷新
          </button>
        </div>
      </header>

      <div class="content">
        <div class="content-inner">
          <p v-if="desktop && state.ignored?.length">已忽略旧版选项：{{ state.ignored.join("、") }}</p>
          <section v-if="!model">
            <p v-if="desktop">桌面版使用独立的明文 SQLite 资料库，包含订阅和节点凭据。请保存在本人私有目录。</p>
            <h2>
              {{
                state.fresh ? "建立独立的代理资料库" : "数据未加载，已暂停写入"
              }}
            </h2>
            <p>
              {{
                state.error ||
                (state.fresh
                  ? "首次启用只创建本应用的资料库，不会修改现有 Clash 配置。若曾使用本程序，请先确认启动环境和数据目录。"
                  : "请检查错误提示并重新读取。")
              }}
            </p>
            <code>{{ state.root }}</code>
            <div class="actions">
              <button
                v-if="state.fresh"
                class="primary"
                :disabled="!!busy"
                @click="init"
              >
                确认创建本机资料库
              </button>
            </div>
          </section>

          <fieldset v-else :disabled="!!busy">
            <!-- 0: 运行概览 -->
            <template v-if="current === 0">
              <div v-if="!state.demo && state.core?.online" class="line" style="margin-bottom: 12px">
                <div class="segmented">
                  <button :class="{ active: overviewTab === 'summary' }" @click="overviewTab = 'summary'">状态速览</button>
                  <button :class="{ active: overviewTab === 'connections' }" @click="overviewTab = 'connections'">实时连接</button>
                </div>
              </div>

              <section v-if="overviewTab === 'connections' && !state.demo && state.core?.online">
                <h2>
                  <span>活跃连接（{{ filteredConns.length }} / {{ connList.length }}）</span>
                  <div class="bar">
                    <label class="switch-label" style="font-size: 12px"><input type="checkbox" v-model="connAuto" /><span>自动刷新 (3s)</span></label>
                    <button :disabled="connLoading" @click="loadConnections">{{ connLoading ? "刷新中…" : "刷新" }}</button>
                  </div>
                </h2>
                <div class="conn-toolbar">
                  <input v-model="connQuery" placeholder="搜索域名、进程或命中规则…" />
                  <select v-model="connInbound">
                    <option value="">全部入口</option>
                    <option v-for="ib in connInbounds" :key="ib" :value="ib">{{ ib }}</option>
                  </select>
                  <button v-if="connQuery || connInbound" @click="connQuery = ''; connInbound = ''">重置</button>
                </div>
                <div style="overflow: auto; max-height: calc(100vh - 305px); border: 1px solid var(--border); border-radius: 8px">
                  <p v-if="!filteredConns.length" style="text-align: center; padding: 24px 0">{{ connLoading ? "正在读取连接…" : "暂无匹配的活跃连接" }}</p>
                  <div v-for="c in filteredConns" :key="c.id" class="item" style="margin: 4px 6px; gap: 8px; align-items: center">
                    <div style="min-width: 0; flex: 1">
                      <div style="display: flex; align-items: center; gap: 6px; flex-wrap: wrap">
                        <strong class="mono cell-ellipsis" style="max-width: 240px" :title="c.host">{{ c.host || "-" }}</strong>
                        <span v-if="c.process" class="tag mono">{{ c.process }}</span>
                        <span class="tag info">{{ c.port ? ":" + c.port : c.inbound }}</span>
                      </div>
                      <small class="mono">{{ c.rule }}{{ c.payload ? "," + c.payload : "" }} → {{ (c.chains || []).slice(-1)[0] || "-" }} · ↑{{ fmtBytes(c.upload) }} ↓{{ fmtBytes(c.download) }}</small>
                    </div>
                    <div class="bar" style="flex-shrink: 0">
                      <button v-if="c.host" @click="quickAddFromConn('rule', c.host)">+ 域名</button>
                      <button v-if="c.process && c.process.toLowerCase().endsWith('.exe')" @click="quickAddFromConn('app', c.process)">+ 进程</button>
                      <button class="danger" @click="closeConn(c.id)">断开</button>
                    </div>
                  </div>
                </div>
              </section>

              <template v-else>
              <div class="metrics">
                <button
                  v-for="(n, i) in count"
                  :key="i"
                  @click="
                    i === 0 ? ((subTab = 'feeds'), navigate(1))
                    : i === 1 ? ((subTab = 'nodes'), navigate(1))
                    : navigate(2)
                  "
                >
                  <component is="NStatistic" v-if="desktop" :label="['订阅来源','节点总数','策略组','托管入口'][i]" :value="n" />
                  <span v-else>{{ ["订阅来源", "节点总数", "策略组", "托管入口"][i] }}</span>
                  <b v-if="!desktop">{{ n }}</b>
                  <component :is="[CloudDownload, Waypoints, Network, Route][i]" :size="18" />
                </button>
              </div>

              <section v-if="desktop && !model.feeds.length" class="intro">
                <Network :size="32" />
                <h2>桌面程序已就绪</h2>
                <p>当前版本未加载真实订阅，原有代理、分流和登录数据保持不变。</p>
              </section>

              <div v-else class="overview-grid">
                <section>
                  <h2>
                    <span>本机入口速览</span>
                    <div class="bar">
                      <button v-if="!state.demo && state.core?.online" :disabled="ovProbeLoading" @click="checkOverviewPorts">{{ ovProbeLoading ? "巡检中…" : "一键巡检" }}</button>
                      <button @click="navigate(2)">配置分流<ArrowRight :size="14" /></button>
                    </div>
                  </h2>
                  <div style="max-height: 260px; overflow-y: auto; padding-right: 2px">
                    <div v-for="rp in reservedPorts" :key="'res-' + rp" class="entry-row">
                      <div class="entry-row-top">
                        <div class="entry-row-addr">
                          <strong class="mono">127.0.0.1:{{ rp }}</strong>
                        </div>
                        <span class="tag"><Lock :size="11" />外部保留（只读）</span>
                      </div>
                      <div v-if="ovProbes[rp]" class="entry-row-sub">
                        <span :class="['tag', delayTone(ovProbes[rp].ms, ovProbes[rp].ok)]">
                          {{ ovProbes[rp].ok ? `${ovProbes[rp].region ? ovProbes[rp].region + ' · ' : ''}${ovProbes[rp].ms}ms${ovProbes[rp].ip ? ' · ' + ovProbes[rp].ip : ''}` : (ovProbes[rp].error || '不可用') }}
                        </span>
                      </div>
                    </div>
                    <div v-for="port in plan?.ports ?? []" :key="'mp-' + port.port" class="entry-row">
                      <div class="entry-row-top">
                        <div class="entry-row-addr">
                          <strong>{{ port.name }}</strong>
                          <span class="mono">127.0.0.1:{{ port.port }}</span>
                        </div>
                        <b>{{ port.group }}</b>
                      </div>
                      <div v-if="ovProbes[port.port]" class="entry-row-sub">
                        <span :class="['tag', delayTone(ovProbes[port.port].ms, ovProbes[port.port].ok)]">
                          {{ ovProbes[port.port].ok ? `${ovProbes[port.port].region ? ovProbes[port.port].region + ' · ' : ''}${ovProbes[port.port].ms}ms${ovProbes[port.port].ip ? ' · ' + ovProbes[port.port].ip : ''}` : (ovProbes[port.port].error || '不可用') }}
                        </span>
                      </div>
                    </div>
                    <p v-if="!reservedPorts.length && !(plan?.ports?.length)">暂无入口配置。</p>
                  </div>
                </section>

                <section>
                  <h2>
                    <span>共享分流摘要</span>
                    <span class="tag info">{{ tallies }} 条启用规则</span>
                  </h2>
                  <p v-if="desktop">{{ state.demo ? "当前为合成演示数据，未读取本机资料库或连接 Clash 内核。" : model.installed && state.core?.online ? "已接管本机 Clash 主进程，策略组与入口按共享方案生效。" : state.core?.online ? "Clash 已连接，可在「分流配置」中点击「保存并应用」接管。" : "当前为本机离线资料库，未连接 Clash 内核。" }}</p>
                  <p v-else>{{ model.installed ? "已接入本机 Clash 主进程，策略组与入口按共享方案生效。" : "尚未接入 Clash 主进程，请先在「分流配置」中校验。" }}</p>
                  <div v-if="plan?.groups?.length" class="quick-grid" style="max-height: 260px; overflow-y: auto; padding-right: 2px">
                    <div v-for="g in plan.groups" :key="g.name" class="quick-card">
                      <strong>{{ g.name }}</strong>
                      <span class="cell-muted" :title="g.node">{{ g.node || "未选节点" }}</span>
                    </div>
                  </div>
                  <p v-else-if="!model.feeds.length">先在「订阅与节点」导入订阅，再配置策略组与入口。</p>
                  <div class="actions" style="margin-top: 12px">
                    <button v-if="!demoOnly" class="primary" @click="navigate(model.feeds.length ? 2 : 1)">
                      {{ model.feeds.length ? "管理分流配置" : "导入订阅" }}<ArrowRight :size="14" />
                    </button>
                  </div>
                </section>
              </div>
              </template>
            </template>

            <!-- 1: 订阅与节点（合并页） -->
            <template v-if="current === 1">
              <div class="line">
                <div class="segmented">
                  <button :class="{ active: subTab === 'feeds' }" @click="subTab = 'feeds'">订阅管理</button>
                  <button :class="{ active: subTab === 'nodes' }" @click="subTab = 'nodes'">节点管理</button>
                </div>
                <small>{{ model.feeds.length }} 个订阅 · {{ nodes.length }} 个节点</small>
              </div>

              <template v-if="subTab === 'feeds'">
                <section v-if="demoOnly && !model.feeds.length" class="intro">
                  <CloudDownload :size="32" />
                  <h2>暂无订阅</h2>
                  <p>演示模式不加载或修改真实订阅。</p>
                </section>

                <div v-if="draft" class="drawer-backdrop" @click.self="clean">
                  <div class="drawer entry" role="dialog" aria-modal="true">
                    <div class="drawer-head">
                      <h2>{{ draft.id ? "编辑订阅" : "添加订阅" }}</h2>
                      <button class="icon-btn" @click="clean">×</button>
                    </div>
                    <div class="drawer-body">
                      <div class="fields">
                        <label>名称<input v-model="draft.name" placeholder="例如：常用线路" /></label>
                        <label>类型<select v-model="draft.kind">
                          <option value="file">本地 YAML 文件</option>
                          <option v-if="!desktop" value="clash">Clash 订阅链接</option>
                          <option v-if="desktop" value="url">HTTPS 订阅链接</option>
                          <option v-if="!desktop" value="uri">节点链接清单</option>
                        </select></label>
                        <label v-if="draft.kind !== 'file'">更新频率<select v-model.number="draft.hours">
                          <option :value="0">仅手动更新</option>
                          <option :value="6">每 6 小时</option>
                          <option :value="12">每 12 小时</option>
                          <option :value="24">每天</option>
                        </select></label>
                        <label>备注<input v-model="draft.note" placeholder="可选" /></label>
                      </div>
                      <div v-if="draft.kind === 'file'" style="margin-top: 10px">
                        <button v-if="desktop" :disabled="state.readOnly" @click="pickLocal('yaml')">选择 YAML 文件</button>
                        <input v-else type="file" accept=".yaml,.yml" @change="readYaml" />
                      </div>
                      <label style="margin-top: 10px">{{ draft.id && draft.kind !== "file" ? "更新地址（留空保留原地址）" : "内容" }}<textarea v-model="draft.source" rows="5" placeholder="HTTPS 订阅地址、节点链接或 YAML 内容" @input="preview = null" /></label>
                      <label class="check" style="margin-top: 10px"><input type="checkbox" v-model="draft.enabled" />启用该订阅</label>
                      <div v-if="preview" style="margin-top: 12px">
                        <p style="margin-bottom: 6px">识别 {{ preview.nodes.length }} 个节点（保存前不会写入）</p>
                        <div style="max-height: 220px; overflow-y: auto; border: 1px solid var(--border); border-radius: 8px; padding: 4px">
                          <div v-for="n in preview.nodes" :key="n.name" class="item" style="margin: 2px 0">
                            <strong class="cell-ellipsis">{{ n.name }}</strong><span class="tag">{{ n.type }}</span>
                          </div>
                        </div>
                      </div>
                    </div>
                    <div class="drawer-foot">
                      <button @click="inspect">解析预览</button>
                      <button @click="clean">取消</button>
                      <button class="primary" @click="mutate('saveFeed', { ...draft, node: preview?.hash || '' })">保存订阅</button>
                    </div>
                  </div>
                </div>

                <section v-if="model.feeds.length || !demoOnly">
                  <h2>
                    <span>订阅列表</span>
                    <button v-if="!demoOnly" class="primary" @click="edit()"><Plus :size="14" />添加订阅</button>
                  </h2>
                  <p v-if="!demoOnly">支持 HTTPS 订阅与本地 YAML 文件导入，导入前可先预览节点列表。</p>
                  <component is="DesktopList" v-if="desktop" :items="model.feeds" :readonly="demoOnly" :busy="!!busy" @edit="edit" @refresh="updateFeed" @remove="removeFeed" />
                  <template v-else>
                    <div v-for="f in model.feeds" :key="f.id" class="item">
                      <div style="min-width: 0">
                        <strong>{{ f.name }}</strong>
                        <div style="margin-top: 2px">
                          <span>{{ f.nodes.length }} 个节点 · {{ f.kind }} · {{ f.enabled ? "已启用" : "已停用" }}</span>
                          <span v-if="f.status" style="margin-left: 8px">· {{ f.status }}</span>
                        </div>
                      </div>
                      <div class="line">
                        <button @click="edit(f)">编辑</button>
                        <button v-if="f.kind !== 'file'" @click="mutate('update', { id: f.id })">立即更新</button>
                        <button class="danger" @click="removeFeed(f)">移除</button>
                      </div>
                    </div>
                    <p v-if="!model.feeds.length">还没有订阅，点击右上角「添加订阅」开始。</p>
                  </template>
                </section>
              </template>

              <template v-else>
                <section v-if="desktop">
                  <component is="DesktopList" :items="nodes" nodes :busy="!!busy" />
                </section>
                <section v-else>
                  <div class="line" style="margin-bottom: 10px">
                    <input v-model="filter" placeholder="搜索节点、协议、来源" @input="page = 0" />
                    <small>{{ rows.length }} 个节点</small>
                  </div>
                  <p style="margin-bottom: 8px">测速仅检测已加载到共享策略组的节点，不会启动独立代理。</p>
                  <div v-if="rows.length">
                    <div class="table-head node-row"><span>节点名称</span><span>协议</span><span>来源订阅</span><span style="text-align: right">延迟</span></div>
                    <div v-for="n in rows.slice(page * 20, page * 20 + 20)" :key="n.id + n.name" class="node-row">
                      <span class="cell-ellipsis" :title="n.name">{{ n.name }}</span>
                      <span><span class="tag">{{ n.type }}</span></span>
                      <span class="cell-muted" :title="n.feed">{{ n.feed }}</span>
                      <button @click="speed(n)"><Activity :size="13" />{{ timings[n.id + n.name] || "测速" }}</button>
                    </div>
                  </div>
                  <p v-else>没有匹配的节点。</p>
                  <div class="actions" style="justify-content: flex-end">
                    <button :disabled="page === 0" @click="page--">上一页</button>
                    <small style="padding: 0 6px">第 {{ page + 1 }} / {{ Math.max(1, Math.ceil(rows.length / 20)) }} 页</small>
                    <button :disabled="(page + 1) * 20 >= rows.length" @click="page++">下一页</button>
                  </div>
                </section>
              </template>
            </template>

            <!-- 2: 分流配置 -->
            <template v-if="demoOnly && current === 2">
              <section v-if="!plan">
                <h2>分流规则预览</h2>
                <p>未加载分流方案。可用 <span class="mono">--demo</span> 启动查看示例分流。</p>
              </section>
              <template v-else>
                <section>
                  <h2><span>本机入口</span><span class="tag info">只读预览</span></h2>
                  <div v-for="rp in reservedPorts" :key="'dr-' + rp" class="item">
                    <div><strong class="mono">127.0.0.1:{{ rp }}</strong><span style="margin-left: 8px">外部入口（不认领）</span></div>
                    <span class="tag"><Lock :size="11" />只读</span>
                  </div>
                  <div v-for="port in plan.ports" :key="port.port" class="item">
                    <div><strong>{{ port.name }}</strong><span class="mono" style="margin-left: 8px">入口 {{ port.port }}</span></div>
                    <div class="line">
                      <span v-if="ovProbes[port.port]" :class="['tag', delayTone(ovProbes[port.port].ms, ovProbes[port.port].ok)]">
                        {{ ovProbes[port.port].ok ? `${ovProbes[port.port].region ? ovProbes[port.port].region + ' · ' : ''}${ovProbes[port.port].ms}ms${ovProbes[port.port].ip ? ' · ' + ovProbes[port.port].ip : ''}` : (ovProbes[port.port].error || '不可用') }}
                      </span>
                      <b>{{ port.group }}</b>
                    </div>
                  </div>
                </section>
                <section>
                  <h2>策略组</h2>
                  <div v-for="g in plan.groups" :key="g.name" class="item">
                    <strong>{{ g.name }}</strong><span class="cell-ellipsis" :title="g.node">{{ g.node || "默认候选" }}</span>
                  </div>
                </section>
                <section>
                  <h2><span>应用与域名规则</span><span class="tag">{{ [...(plan.apps ?? []), ...(plan.rules ?? [])].length }} 条</span></h2>
                  <div class="table-head rule-row"><span>匹配目标</span><span>入口 / 类型</span><span>状态</span><span style="text-align: right">目标出口</span></div>
                  <div v-for="(rule, idx) in [...(plan.apps ?? []), ...(plan.rules ?? [])]" :key="idx" class="rule-row">
                    <span class="cell-ellipsis mono" :title="rule.process || rule.value">{{ rule.process || rule.value }}</span>
                    <span class="cell-muted">{{ rule.process ? "应用进程" : rule.port || "TUN" }}</span>
                    <span><span :class="['tag', rule.enabled ? 'ok' : 'warn']">{{ rule.enabled ? "已启用" : "已禁用" }}</span></span>
                    <b style="text-align: right">{{ rule.enabled ? rule.group : "不编译" }}</b>
                  </div>
                </section>
              </template>
            </template>

            <Shared
              v-else-if="current === 2"
              ref="editor"
              :key="model.revision"
              :info="model"
              :busy="!!busy"
              @lock="(s: string) => (busy = s)"
              @updated="reloadEditor"
            />

            <!-- 3: 设置（合并：外观与常规 / 备份与移动导出 / 路径与日志） -->
            <div v-if="current === 3" class="settings-grid">
              <div class="line">
                <div class="segmented">
                  <button :class="{ active: setTab === 'general' }" @click="setTab = 'general'">外观与常规</button>
                  <button :class="{ active: setTab === 'backup' }" @click="setTab = 'backup'">备份与移动导出</button>
                  <button :class="{ active: setTab === 'logs' }" @click="setTab = 'logs'">路径与日志</button>
                </div>
              </div>

              <section v-if="setTab === 'general'">
                <h2>外观与交互</h2>
                <div class="setting-row">
                  <div class="setting-meta">
                    <strong>主题模式</strong>
                    <small>切换后立即生效并保存在当前环境</small>
                  </div>
                  <div class="segmented">
                    <button v-for="opt in [['system','跟随系统'],['light','浅色'],['dark','深色']]" :key="opt[0]" :class="{ active: themeMode === opt[0] }" @click="applyTheme(opt[0] as any)">{{ opt[1] }}</button>
                  </div>
                </div>
                <div class="setting-row">
                  <div class="setting-meta">
                    <strong>界面密度</strong>
                    <small>紧凑模式可在单屏展示更多节点与规则</small>
                  </div>
                  <div class="segmented">
                    <button :class="{ active: densityMode === 'normal' }" @click="applyDensity('normal')">标准</button>
                    <button :class="{ active: densityMode === 'compact' }" @click="applyDensity('compact')">紧凑</button>
                  </div>
                </div>
                <div class="setting-row">
                  <div class="setting-meta">
                    <strong>关闭窗口行为</strong>
                    <small>关闭主窗口时的动作（无论退出或最小化均不影响 Clash 运行）</small>
                  </div>
                  <div v-if="desktop" class="segmented">
                    <button :class="{ active: !closeToTray }" @click="applyCloseToTray(false)">直接退出</button>
                    <button :class="{ active: closeToTray }" @click="applyCloseToTray(true)">最小化到托盘</button>
                  </div>
                  <span v-else class="tag">直接退出</span>
                </div>
                <div class="setting-row">
                  <div class="setting-meta">
                    <strong>ProxyManager</strong>
                    <small>{{ desktop ? `Go + Vue 3 + Wails 桌面版 · v${state.version || "0.1.0-beta.1"}${state.commit && state.commit !== "dev" ? " (" + state.commit + ")" : ""}` : "" }}</small>
                  </div>
                  <span class="tag">MIT / 开源许可详见随包文件</span>
                </div>
              </section>

              <template v-else-if="setTab === 'backup'">
                <section v-if="demoOnly" class="intro">
                  <ShieldCheck :size="32" />
                  <h2>备份与迁移</h2>
                  <p>演示模式未开放导入与导出，不会读取现有备份。</p>
                </section>
                <section v-else>
                  <h2>备份与同步</h2>
                  <p>导出或导入无密码 JSON 备份文件（.pm.json），包含订阅与节点信息，请妥善保管、勿上传公开仓库。导入时默认「覆盖同步」，多台电脑反复同步零重复。</p>
                  <div class="setting-row" style="margin-bottom: 12px">
                    <div class="setting-meta">
                      <strong>导入模式</strong>
                      <small>跨设备同步推荐「覆盖同步」；合并多份配置选「追加合并」</small>
                    </div>
                    <div class="segmented">
                      <button :class="{ active: importMode === 'replace' }" @click="importMode = 'replace'">覆盖同步</button>
                      <button :class="{ active: importMode === 'append' }" @click="importMode = 'append'">追加合并</button>
                    </div>
                  </div>
                  <div class="actions">
                    <button class="primary" @click="backup()">导出备份 (.pm.json)</button>
                    <template v-if="desktop">
                      <button :disabled="state.readOnly" @click="pickLocal('pack')">选择备份文件</button>
                      <span class="cell-ellipsis" style="max-width:200px" :title="pack?.name">{{ pack?.name || '未选择文件' }}</span>
                    </template>
                    <input v-else type="file" accept=".json,.pm.json" @change="pack = ($event.target as HTMLInputElement).files?.[0]" />
                    <button :disabled="!pack || (desktop && state.readOnly)" @click="restore">导入备份</button>
                  </div>

                  <div v-if="model.imported" class="actions" style="margin-top: 14px">
                    <button class="danger" @click="mutate('discard', {}, { title: '移除迁移草稿？', message: '仅移除迁移草稿，已导入的订阅将保留。', confirmText: '确认移除', danger: true })">移除迁移草稿</button>
                  </div>
                </section>
              </template>

              <template v-else>
                <section>
                  <h2>内核与路径</h2>
                  <div class="path-row" style="margin-bottom: 12px">
                    <code>{{ state.root }}</code>
                    <button @click="copyPath(state.root)"><Copy :size="13" />复制路径</button>
                  </div>
                  <div class="setting-row">
                    <div class="setting-meta">
                      <strong>外部保留端口（只读）</strong>
                      <small>自动从本机 Clash 配置探测，禁止重复添加到托管入口</small>
                    </div>
                    <div class="line">
                      <span v-for="rp in reservedPorts" :key="rp" class="tag mono"><Lock :size="11" />{{ rp }}</span>
                      <span v-if="!reservedPorts.length" class="tag">无</span>
                    </div>
                  </div>
                </section>
                <section v-if="!demoOnly">
                  <h2>Clash 配置目录</h2>
                  <p>留空则自动探测 Clash Verge Rev 默认目录；便携版或自定义安装请填写目录路径并保存。</p>
                  <div class="path-row" style="margin-bottom: 10px">
                    <code :title="state.effectiveClashHome">当前生效：{{ state.effectiveClashHome || "未检测到" }}</code>
                  </div>
                  <div class="actions">
                    <input v-model="clashHomeDraft" placeholder="留空自动探测" style="flex: 1; min-width: 220px" />
                    <button class="primary" :disabled="state.readOnly" @click="saveClashHome">保存目录</button>
                  </div>
                </section>
              </template>
            </div>
          </fieldset>
        </div>
      </div>
    </main>
  </div>
</template>
