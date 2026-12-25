<script setup lang="ts">
import { ref, computed, onMounted, watch } from "vue";
import {
  Network,
  Plus,
  ArrowUp,
  ArrowDown,
  Trash2,
  CheckCircle2,
  RotateCcw,
  MoreHorizontal,
  Copy,
} from "lucide-vue-next";
import { api, desktop, state } from "./api";
import { confirmDialog, pushToast } from "./ui";

type Feed = {
  id: string;
  name: string;
  enabled: boolean;
  nodes: { name: string }[];
};
type Group = { name: string; feed: string; filter: string; node: string };
type Port = {
  name: string;
  port: number;
  group: string;
  split: boolean;
  region?: string;
};
type Rule = {
  port: number;
  kind: string;
  value: string;
  group: string;
  enabled: boolean;
};
type AppRoute = { process: string; group: string; enabled: boolean };
type Plan = {
  apps?: AppRoute[] | null;
  groups: Group[];
  ports: Port[];
  rules: Rule[];
};

const props = defineProps<{
  busy?:boolean;
  info: {
    demo: boolean;
    revision: number;
    feeds: Feed[];
    shared: Plan | null;
    imported: Plan | null;
    installed: boolean;
    templates?: {
      id: string;
      name: string;
      description: string;
      error?: string | null;
      plan?: Plan | null;
    }[];
  };
}>();

const emit = defineEmits<{ updated: []; lock: [string] }>();
const clone = (p: Plan): Plan => JSON.parse(JSON.stringify(p));
const empty = (): Plan => ({ groups: [], ports: [], rules: [], apps: [] });
const plan = ref(clone(props.info.shared ?? props.info.imported ?? empty()));
const status = ref<any>({ current: {}, ports: [] }),
  section = ref(plan.value.groups.length ? 1 : 0),
  error = ref(""),
  preview = ref<any>(),
  checks = ref<Record<number, string>>({});

const parts = ["策略组", "专用端口", "全局分流"];
const moreOpen = ref(false);
const groupSearch = ref("");
const portSearch = ref("");
const appSearch = ref("");
const appPage = ref(0);
const globalSub = ref<"rules" | "apps">("rules");
const editGroupIdx = ref<number | null>(null);
const editPortIdx = ref<number | null>(null);

const filteredGroups = computed(() =>
  plan.value.groups
    .map((g, i) => ({ g, i }))
    .filter(({ g }) =>
      !groupSearch.value ||
      [g.name, g.node, feedName(g.feed)].join(" ").toLowerCase().includes(groupSearch.value.toLowerCase()),
    ),
);
const filteredPorts = computed(() =>
  plan.value.ports
    .map((x, i) => ({ x, i }))
    .filter(({ x }) =>
      !portSearch.value ||
      [x.name, String(x.port), x.group].join(" ").toLowerCase().includes(portSearch.value.toLowerCase()),
    ),
);
const filteredApps = computed(() =>
  (plan.value.apps || [])
    .map((a, i) => ({ a, i }))
    .filter(({ a }) =>
      !appSearch.value ||
      [a.process, a.group].join(" ").toLowerCase().includes(appSearch.value.toLowerCase()),
    ),
);
const feedName = (id: string) =>
  enabled.value.find((f) => f.id === id)?.name || id || "未绑定";
const enabled = computed(() => props.info.feeds.filter((x) => x.enabled));
const reserved = computed(() => state.value?.reserved ?? {});
const presets = computed<{ name: string; processes: string[] }[]>(
  () => state.value?.presets ?? [],
);
const targets = computed(() => [
  ...plan.value.groups.map((g) => g.name),
  ...(reserved.value.targets ?? ["DIRECT", "REJECT"]),
]);
const split = computed(() => plan.value.ports.filter((x) => x.split));
const dirty = computed(
  () =>
    JSON.stringify(plan.value) !==
    JSON.stringify(props.info.shared ?? props.info.imported ?? empty()),
);
defineExpose({ quickAddRule, quickAddApp, dirty });

const active = (p: Port) =>
  status.value.ports?.some((x: any) => x.port === p.port && x.active);
const request = (action: string, args: any = {}) =>
  api("proxies", {
    op: "shared-" + action,
    revision: props.info.revision,
    ...args,
  });

const candidates = (g: Group) =>
  enabled.value
    .find((f) => f.id === g.feed)
    ?.nodes.filter(
      (n) =>
        !g.filter ||
        g.filter
          .split("|")
          .map((s) => s.trim())
          .some(
            (s) =>
              s &&
              (s.startsWith("=")
                ? n.name === s.slice(1)
                : n.name.toLowerCase().includes(s.toLowerCase())),
          ),
    ) || [];

function setFeed(g: Group, id: string) {
  g.feed = id;
  choose(g);
}
function choose(g: Group) {
  if (!candidates(g).some((n) => n.name === g.node))
    g.node = candidates(g)[0]?.name || "";
}
function move(i: number, offset: number) {
  const r = plan.value.rules;
  r.splice(i + offset, 0, ...r.splice(i, 1));
}
function addGroup() {
  const g = {
    name: "策略" + (plan.value.groups.length + 1),
    feed: enabled.value[0]?.id || "",
    filter: "",
    node: "",
  };
  choose(g);
  plan.value.groups.push(g);
  editGroupIdx.value = plan.value.groups.length - 1;
}
function addPort() {
  const blocked: number[] = reserved.value.ports ?? [];
  let port = reserved.value.portsFrom ?? 17892;
  while (plan.value.ports.some((x) => x.port === port) || blocked.includes(port))
    port++;
  plan.value.ports.push({
    port,
    name: "入口 " + port,
    group: targets.value[0],
    split: false,
  });
  editPortIdx.value = plan.value.ports.length - 1;
}
function rename(g: Group, ev: Event) {
  const name = (ev.target as HTMLInputElement).value.trim();
  for (const x of [
    ...plan.value.rules,
    ...plan.value.ports,
    ...(plan.value.apps || []),
  ])
    if (x.group === g.name) x.group = name;
  g.name = name;
}
function changePort(p: Port, ev: Event) {
  const next = Number((ev.target as HTMLInputElement).value);
  setPort(p,next);
}
function setPort(p:Port,next:number|null){
  if(next===null)return;
  for (const r of plan.value.rules) if (r.port === p.port) r.port = next;
  p.port = next;
}
const procOpen = ref(false);
const procLoading = ref(false);
const procSearch = ref("");
const procGroup = ref("");
const procList = ref<{ name: string; count: number }[]>([]);
const procPicked = ref<string[]>([]);
const existingAppSet = computed(
  () => new Set((plan.value.apps ?? []).map((a) => a.process.toLowerCase())),
);
const filteredProcs = computed(() => {
  const q = procSearch.value.trim().toLowerCase();
  return procList.value.filter(
    (p) => !q || p.name.toLowerCase().includes(q),
  );
});
async function loadProcesses() {
  procLoading.value = true;
  try {
    const res = await api("proxies", { op: "list-processes" });
    procList.value = res?.items ?? [];
  } catch (e: any) {
    pushToast(e?.message || "读取运行进程失败", "err");
  } finally {
    procLoading.value = false;
  }
}
function openProcPicker() {
  if (!plan.value.groups.length) return;
  procGroup.value = plan.value.groups[0].name;
  procPicked.value = [];
  procSearch.value = "";
  procOpen.value = true;
  loadProcesses();
}
function toggleProc(name: string) {
  if (existingAppSet.value.has(name.toLowerCase())) return;
  const idx = procPicked.value.indexOf(name);
  if (idx >= 0) procPicked.value.splice(idx, 1);
  else procPicked.value.push(name);
}
function addPickedProcs() {
  if (!procPicked.value.length || !procGroup.value) return;
  plan.value.apps ??= [];
  let added = 0;
  for (const name of procPicked.value) {
    if (!existingAppSet.value.has(name.toLowerCase())) {
      plan.value.apps.push({ process: name, group: procGroup.value, enabled: true });
      added++;
    }
  }
  pushToast(`已添加 ${added} 个应用进程`, "ok");
  procOpen.value = false;
}
const portProbeLoading = ref(false);
const portProbes = ref<Record<number, { ok: boolean; ms: number; ip?: string; region?: string; error?: string }>>({});
async function checkAllPorts() {
  portProbeLoading.value = true;
  try {
    const res = await api("proxies", { op: "shared-check-all" });
    const next: Record<number, any> = {};
    for (const it of res?.items ?? []) next[it.port] = it;
    portProbes.value = next;
    pushToast("端口巡检已完成", "ok");
  } catch (e: any) {
    pushToast(e?.message || "端口巡检失败", "err");
  } finally {
    portProbeLoading.value = false;
  }
}
function delayTone(ms: number, ok: boolean): string {
  if (!ok || ms < 0) return "danger";
  if (ms < 300) return "ok";
  if (ms < 800) return "warn";
  return "danger";
}

const batchDelayLoading = ref(false);
const batchDelays = ref<Record<string, { delay: number; ok: boolean; error?: string }>>({});
const sortByDelay = ref(false);
async function runBatchDelay(g: Group) {
  batchDelayLoading.value = true;
  try {
    const res = await api("proxies", { op: "delay-batch", name: g.name });
    const next: Record<string, any> = {};
    for (const it of res?.items ?? []) next[it.node] = it;
    batchDelays.value = next;
    pushToast(`已完成 ${Object.keys(next).length} 个节点测速`, "ok");
  } catch (e: any) {
    pushToast(e?.message || "批量测速失败", "err");
  } finally {
    batchDelayLoading.value = false;
  }
}
function sortedCandidates(g: Group) {
  const list = candidates(g).slice();
  if (!sortByDelay.value) return list;
  return list.sort((a, b) => {
    const da = batchDelays.value[a.name];
    const db = batchDelays.value[b.name];
    const va = da && da.ok && da.delay >= 0 ? da.delay : 999999;
    const vb = db && db.ok && db.delay >= 0 ? db.delay : 999999;
    return va - vb;
  });
}
function nodeLabel(name: string) {
  const d = batchDelays.value[name];
  if (!d) return name;
  return d.ok && d.delay >= 0 ? `${name} · ${d.delay}ms` : `${name} · 超时`;
}
function quickAddRule(host: string) {
  section.value = 2;
  globalSub.value = "rules";
  if (!host || !targets.value.length) return;
  const val = host.trim().toLowerCase();
  const kind = /^\d{1,3}(\.\d{1,3}){3}$/.test(val) ? "IP-CIDR" : "DOMAIN-SUFFIX";
  const finalVal = kind === "IP-CIDR" ? `${val}/32` : val;
  const exists = plan.value.rules.some(
    (r) => r.enabled && r.port === 0 && r.kind === kind && r.value.toLowerCase() === finalVal,
  );
  if (exists) {
    pushToast(`TUN 规则 ${finalVal} 已存在`, "info");
    return;
  }
  plan.value.rules.unshift({
    port: 0,
    kind,
    value: finalVal,
    group: plan.value.groups[0]?.name || targets.value[0],
    enabled: true,
  });
  pushToast(`已添加规则 ${finalVal}（顶部高优先级），记得保存并应用`, "ok");
}
function quickAddApp(procName: string) {
  section.value = 2;
  globalSub.value = "apps";
  if (!procName || !plan.value.groups.length) return;
  plan.value.apps ??= [];
  const exists = plan.value.apps.some((a) => a.process.toLowerCase() === procName.toLowerCase());
  if (exists) {
    pushToast(`应用规则 ${procName} 已存在`, "info");
    return;
  }
  plan.value.apps.push({ process: procName, group: plan.value.groups[0].name, enabled: true });
  pushToast(`已添加应用 ${procName}，记得保存并应用`, "ok");
}
const addAppOpen = ref(false);
const newApp = ref<AppRoute>({ process: "", group: "", enabled: true });
const previewOpen = ref(false);
function addApp() {
  newApp.value = {
    process: "",
    group: plan.value.groups[0]?.name || "",
    enabled: true,
  };
  addAppOpen.value = true;
}
function submitNewApp() {
  const process = newApp.value.process.trim();
  if (!process) {
    pushToast("请输入进程名，例如 app.exe", "err");
    return;
  }
  if (!newApp.value.group) {
    pushToast("请选择目标策略组", "err");
    return;
  }
  plan.value.apps ??= [];
  if (plan.value.apps.some((a) => a.process.toLowerCase() === process.toLowerCase())) {
    pushToast(`应用规则 ${process} 已存在`, "info");
    return;
  }
  plan.value.apps.unshift({
    process,
    group: newApp.value.group,
    enabled: newApp.value.enabled,
  });
  appPage.value = 0;
  addAppOpen.value = false;
  pushToast(`已添加应用 ${process}，记得保存`, "ok");
}
function addPreset(p: { name: string; processes: string[] }) {
  plan.value.apps ??= [];
  const group = plan.value.groups[0]?.name || "";
  for (const process of p.processes) {
    if (
      plan.value.apps.some(
        (a) => a.process.toLowerCase() === process.toLowerCase(),
      )
    )
      continue;
    plan.value.apps.push({ process, group, enabled: true });
  }
}
function replaceRules(rules:Rule[]){plan.value.rules=rules}
function addRule() {
  plan.value.rules.push({
    port: split.value[0]?.port || 0,
    kind: "DOMAIN-SUFFIX",
    value: "",
    group: targets.value[0],
    enabled: true,
  });
}
async function template(p: Plan) {
  if (dirty.value) {
    const ok = await confirmDialog({
      title: "替换当前编辑？",
      message: "将替换当前尚未应用的分流编辑内容。",
      confirmText: "替换",
      danger: true,
    });
    if (!ok) return;
  }
  plan.value = clone(p);
}
async function run(msg: string, fn: () => Promise<void>) {
  error.value = "";
  emit("lock", msg);
  try {
    await fn();
  } catch (e: any) {
    error.value = e.message;
    preview.value = null;
    pushToast(e.message, "err");
  } finally {
    emit("lock", "");
  }
}
async function reload() {
  status.value = await request("status");
}
watch(
  () => props.info,
  () => {
    if (props.info.installed) run("刷新共享内核", reload);
  },
);
onMounted(() => {
  if (props.info.installed) run("正在读取共享内核", reload);
});
watch(
  plan,
  () => {
    preview.value = null;
    checks.value = {};
  },
  { deep: true },
);
function test(p: Port) {
  run("正在检测当前端口", async () => {
    const res = await request("check", { id: String(p.port) });
    checks.value[p.port] =
      "当前出口 · " +
      res.region +
      " " +
      res.ip +
      " · Google " +
      res.ms +
      " ms";
    pushToast(checks.value[p.port], "ok");
  });
}
async function finishDesktop(mobile: boolean) {
  if (mobile && !await confirmDialog({
    title: "导出移动端 YAML？",
    message: "包含明文节点凭据，仅保留已启用的 TUN 域名分流。主档案、进程和专用入口不随文件导出。请妥善保管，并核对未匹配流量的处理方式。",
    confirmText: "导出",
  })) return;
  if (!mobile && props.info.imported && !await confirmDialog({
    title: "确认保存当前方案？",
    message: "保存会替换本机方案并清除迁移草稿。如需先载入草稿，请取消并点击「载入迁移草稿」。",
    confirmText: "保存并清除草稿",
    danger: true,
  })) return;
  run(mobile ? "导出移动配置" : "保存分流", async () => {
    await request(mobile ? "mobile" : "save", { plan: plan.value, source: preview.value?.token || "" });
    pushToast(mobile ? "移动配置已导出" : "分流已保存到本机，未修改 Clash", "ok");
    if (!mobile) emit("updated");
  });
}
function portRules(port: number) {
  return plan.value.rules
    .map((rule, idx) => ({ rule, idx }))
    .filter(({ rule }) => rule.port === port);
}
function addPortRule(p: Port) {
  plan.value.rules.push({
    port: p.port,
    kind: "DOMAIN-SUFFIX",
    value: "",
    group: targets.value[0] || p.group,
    enabled: true,
  });
}
async function copyAddr(port: number) {
  const addr = `127.0.0.1:${port}`;
  try {
    await navigator.clipboard.writeText(addr);
    pushToast(`已复制 ${addr}`, "ok");
  } catch {
    pushToast("复制失败，请手动复制", "err");
  }
}
async function saveDirect() {
  if (props.info.imported && !await confirmDialog({
    title: "确认保存当前方案？",
    message: "保存会替换本机方案并清除迁移草稿。如需先载入草稿，请取消并点击「更多 → 载入迁移草稿」。",
    confirmText: "保存并清除草稿",
    danger: true,
  })) return;
  run("保存配置", async () => {
    await request("save", { plan: plan.value, source: preview.value?.token || "" });
    pushToast("已保存到本机，未修改 Clash", "ok");
    emit("updated");
  });
}
async function saveAndApply() {
  if (props.info.imported) {
    if (!await confirmDialog({
      title: "确认保存并应用？",
      message: "将替换本机方案、清除迁移草稿并热加载当前 Clash 档案，已有连接可能短暂中断。",
      confirmText: "保存并应用",
      danger: true,
    })) return;
  } else {
    if (!await confirmDialog({
      title: "保存并应用到 Clash？",
      message: "将保存到本机并热加载当前 Clash 档案，已有连接可能短暂中断。",
      confirmText: "保存并应用",
    })) return;
  }
  run("正在保存并应用到 Clash", async () => {
    await request("save", { plan: plan.value, source: preview.value?.token || "" });
    try {
      await request("apply", { source: preview.value?.token || "", plan: plan.value });
    } catch (e: any) {
      const msg = String(e?.message || "");
      if (msg.includes("检测到非空白扩展脚本") || msg.includes("已被外部修改")) {
        const forceOk = await confirmDialog({
          title: "强制接管现有扩展脚本？",
          message: "检测到当前 Clash 档案存在非空白或外部修改的扩展脚本。确认后将先自动备份原脚本到 script-backups，再覆盖接管。",
          confirmText: "备份并强制接管",
          danger: true,
        });
        if (!forceOk) {
          emit("updated");
          return;
        }
        await request("apply", { source: preview.value?.token || "", plan: plan.value, force: true });
      } else {
        emit("updated");
        throw e;
      }
    }
    pushToast("已保存并应用到 Clash", "ok");
    emit("updated");
  });
}
function inspect() {
  run(desktop ? "离线校验配置" : "检查端口、策略组及 Mihomo 配置", async () => {
    preview.value = await request("preview", { plan: plan.value });
    previewOpen.value = true;
    pushToast("预览已生成", "ok");
  });
}
async function apply(undo = false) {
  const ok = await confirmDialog(
    undo
      ? {
          title: "还原接入前配置？",
          message: "将还原管理前的档案脚本并移除全部托管入口与规则。",
          confirmText: "确认还原",
          danger: true,
        }
      : {
          title: "确认应用到 Clash？",
          message: "将热加载当前 Clash 档案，已有连接可能短暂中断。",
          confirmText: "确认应用",
        },
  );
  if (!ok) return;
  run("正在验证并加载，完成前请勿退出", async () => {
    try {
      await request(undo ? "revert" : "apply", {
        source: preview.value?.token || "",
        plan: plan.value,
      });
    } catch (e: any) {
      const msg = String(e?.message || "");
      if (
        !undo &&
        (msg.includes("检测到非空白扩展脚本") || msg.includes("已被外部修改"))
      ) {
        const forceOk = await confirmDialog({
          title: "强制接管现有扩展脚本？",
          message:
            "检测到当前 Clash 档案存在非空白或外部修改的扩展脚本。确认后将先自动备份原脚本到 script-backups，再覆盖接管。",
          confirmText: "备份并强制接管",
          danger: true,
        });
        if (!forceOk) return;
        await request("apply", {
          source: preview.value?.token || "",
          plan: plan.value,
          force: true,
        });
      } else {
        throw e;
      }
    }
    pushToast(undo ? "已还原接入前配置" : "共享分流已应用", "ok");
    emit("updated");
  });
}
async function select(g: Group, e: Event) {
  const el = e.target as HTMLSelectElement;
  const node = el.value;
  el.value = status.value.current[g.name];
  const ok = await confirmDialog({
    title: "切换策略组节点？",
    message: `将 ${g.name} 切换至 ${node}。现有长连接可能继续使用原出口。`,
    confirmText: "切换",
  });
  if (!ok) return;
  run("正在切换并核对出口", async () => {
    await request("select", {
      name: g.name,
      node,
      source: status.value.current[g.name],
    });
    pushToast(`${g.name} 已切换至 ${node}`, "ok");
    emit("updated");
  });
}
</script>

<template>
  <div class="shared">
    <section>
      <div class="rowtop">
        <div class="head">
          <Network :size="18" />Clash 共享内核
          <span
            class="tag"
            :class="{ ok: info.installed && status.connected }"
          >{{
            info.demo
              ? "演示"
              : info.installed
                ? status.connected
                  ? "已接入"
                  : "待核对"
                : "未接入"
          }}</span>
        </div>

        <div class="bar">
          <div class="more-menu">
            <button @click="moreOpen = !moreOpen"><MoreHorizontal :size="14" />更多</button>
            <div v-if="moreOpen" class="more-pop">
              <button v-if="desktop" @click="moreOpen = false; inspect()">查看生成规则</button>
              <button v-if="desktop" @click="moreOpen = false; finishDesktop(true)">导出移动端 YAML</button>
              <button v-if="info.imported" @click="moreOpen = false; template(info.imported)">载入迁移草稿</button>
              <button v-if="info.installed" class="danger" @click="moreOpen = false; apply(true)"><RotateCcw :size="13" />还原接入前配置</button>
            </div>

          </div>

          <button v-if="desktop && !state.readOnly" @click="saveDirect">保存</button>
          <button v-if="desktop && !state.readOnly && !state.demo && state.core?.online" class="primary" @click="saveAndApply">保存并应用</button>
          <button v-else-if="!desktop" class="primary" @click="inspect">预览与校验</button>
        </div>

      </div>

      <p v-if="desktop">离线编辑 · 仅保存到桌面资料库，不监听端口或加载 Clash。<span v-if="state.external?.length">外部保留端口 {{ state.external.join("、") }}</span></p>
      <p v-else style="margin-top: 8px">
        共享 Clash 主进程，端口仅监听本机。保留主档案的规则和已有端口。订阅更新后请重新预览并应用。
      </p>
      <div v-if="info.installed" class="live">
        <label v-for="g in info.shared?.groups" :key="g.name">
          {{ g.name }} · 当前节点
          <select
            :disabled="dirty || !status.current[g.name]"
            :value="status.current[g.name] || ''"
            @change="select(g, $event)"
          >
            <option value="" disabled>未加载，请检查当前档案</option>
            <option v-for="n in candidates(g)" :key="n.name" :value="n.name">
              {{ n.name }}
            </option>
          </select>
        </label>
      </div>

    </section>

    <div v-if="info.imported && !info.installed" class="notice warn">
      存在迁移草稿。请核对当前方案，按需载入草稿后再预览。
    </div>


    <div class="rowtop">
      <div class="segmented">
        <button
          v-for="(s, i) in parts"
          :key="s"
          :class="{ active: i === section }"
          @click="section = i"
        >
          {{ s }}
        </button>

      </div>

      <small>{{ dirty ? (desktop ? "草稿 · 尚未保存" : "草稿 · 尚未应用") : "已保存配置" }}</small>
    </div>


    <div v-if="error" class="inline-alert" role="alert">{{ error }}</div>

    <!-- 0: 策略组（紧凑摘要行 + 抽屉编辑） -->
    <section v-if="section === 0">
      <h3>
        <span>策略组（{{ plan.groups.length }}）</span>
        <button :disabled="!enabled.length" @click="addGroup"><Plus :size="14" />添加策略组</button>
      </h3>
      <div class="line" style="margin-bottom: 4px">
        <input v-model="groupSearch" placeholder="搜索策略组、默认节点或订阅…" style="max-width: 300px; margin-top: 0" />
        <small>点击「编辑」在右侧抽屉中调整节点与筛选</small>
      </div>

      <p v-if="!enabled.length" style="margin-top: 8px">请先在「订阅与节点」中启用一个订阅。</p>
      <div v-if="filteredGroups.length" class="compact-list">
        <div v-for="{ g, i } in filteredGroups" :key="i" class="summary-row">
          <div class="summary-main">
            <strong>{{ g.name }}</strong>
            <span class="cell-ellipsis" :title="g.node || '未选节点'">{{ g.node || "未选节点" }}</span>
            <span class="tag">{{ feedName(g.feed) }}</span>
            <small>{{ candidates(g).length }} 个候选</small>
          </div>

          <div class="summary-actions">
            <button @click="editGroupIdx = i">编辑</button>
            <button class="danger" @click="plan.groups.splice(i, 1); if (editGroupIdx === i) editGroupIdx = null;">移除</button>
          </div>

        </div>

      </div>

      <p v-else-if="enabled.length" style="margin-top: 8px">没有匹配的策略组。</p>
    </section>

    <!-- 1: 专用端口（紧凑摘要行 + 抽屉编辑） -->
    <section v-if="section === 1">
      <h3>
        <span>专用端口（{{ plan.ports.length }}）</span>
        <div class="bar">
          <button v-if="!state.demo && state.core?.online" :disabled="portProbeLoading || !plan.ports.length" @click="checkAllPorts">
            {{ portProbeLoading ? "巡检中…" : "一键巡检" }}
          </button>
          <button @click="addPort"><Plus :size="14" />添加端口</button>
        </div>
      </h3>
      <div class="line" style="margin-bottom: 4px">
        <input v-model="portSearch" placeholder="搜索端口名称、端口号或默认出口…" style="max-width: 300px; margin-top: 0" />
        <small>点击「编辑」在右侧抽屉配置模式及专属域名规则</small>
      </div>

      <div v-if="filteredPorts.length" class="compact-list">
        <div v-for="{ x, i } in filteredPorts" :key="i" class="summary-row">
          <div class="summary-main">
            <strong>{{ x.name }}</strong>
            <span class="addr-chip">127.0.0.1:{{ x.port }}<button class="icon-btn" style="border:0;width:20px;height:20px" title="复制地址" @click="copyAddr(x.port)"><Copy :size="12" /></button></span>
            <span :class="['tag', x.split ? 'info' : '']">{{ x.split ? `分流（${portRules(x.port).length} 条）` : "固定出口" }}</span>
            <small>{{ x.group }}</small>
            <span v-if="active(x)" class="tag ok">运行中</span>
            <span v-if="portProbes[x.port]" :class="['tag', delayTone(portProbes[x.port].ms, portProbes[x.port].ok)]">
              {{ portProbes[x.port].ok ? `${portProbes[x.port].region ? portProbes[x.port].region + ' · ' : ''}${portProbes[x.port].ms}ms${portProbes[x.port].ip ? ' · ' + portProbes[x.port].ip : ''}` : (portProbes[x.port].error || '不可用') }}
            </span>
          </div>

          <div class="summary-actions">
            <button v-if="active(x) && !info.demo" @click="test(x)">检测</button>
            <button @click="editPortIdx = i">编辑</button>
            <button class="danger" @click="plan.ports.splice(i, 1); plan.rules = plan.rules.filter((r) => r.port !== x.port); if (editPortIdx === i) editPortIdx = null;">移除</button>
          </div>

        </div>

      </div>

      <p v-else style="margin-top: 8px">先在「策略组」中添加出口，再按需创建本机端口。</p>
    </section>

    <!-- 2: 全局分流（二级切换避免上下堆叠拉长） -->
    <template v-if="section === 2">
      <div class="line">
        <div class="segmented">
          <button :class="{ active: globalSub === 'rules' }" @click="globalSub = 'rules'">域名规则（{{ plan.rules.length }}）</button>
          <button :class="{ active: globalSub === 'apps' }" @click="globalSub = 'apps'">应用进程（{{ (plan.apps || []).length }}）</button>
        </div>

      </div>


      <template v-if="globalSub === 'rules'">
        <section v-if="desktop">
          <component is="RuleTable" :rules="plan.rules" :targets="targets" :ports="split.map(p=>p.port)" :readonly="!!state.readOnly" :busy="!!props.busy" @change="replaceRules" />
        </section>
        <section v-else>
          <h3><span>域名分流规则</span><button @click="addRule"><Plus :size="14" />添加规则</button></h3>
          <div class="scroll-box">
            <div v-for="(r, i) in plan.rules" :key="i" class="rule">
              <input type="checkbox" v-model="r.enabled" aria-label="启用" />
              <select v-model="r.port" aria-label="入口"><option :value="0">TUN</option><option v-for="p in split" :key="p.port" :value="p.port">{{ p.port }}</option></select>
              <select v-model="r.kind" aria-label="匹配方式"><option value="DOMAIN-SUFFIX">域名后缀</option><option value="DOMAIN">精确域名</option><option v-if="r.port" value="DOMAIN-KEYWORD">关键词</option></select>
              <input v-model.trim="r.value" placeholder="example.com" />
              <select v-model="r.group" aria-label="出口"><option v-for="t in targets" :key="t">{{ t }}</option></select>
              <button @click="move(i, -1)" :disabled="!i" title="上移"><ArrowUp :size="14" /></button>
              <button @click="move(i, 1)" :disabled="i === plan.rules.length - 1" title="下移"><ArrowDown :size="14" /></button>
              <button @click="plan.rules.splice(i, 1)" title="删除"><Trash2 :size="14" /></button>
            </div>

          </div>

        </section>
      </template>

      <section v-else>
        <div class="rowtop">
          <h3 style="margin: 0">Windows 应用分流</h3>
          <div class="bar">
            <button v-for="p in presets" :key="p.name" class="preset-chip" :disabled="!plan.groups.length" @click="addPreset(p)"><Plus :size="12" />{{ p.name }}</button>
            <button :disabled="!plan.groups.length || state.demo || state.readOnly" @click="openProcPicker">选择运行中进程</button>
            <button :disabled="!plan.groups.length" @click="addApp"><Plus :size="14" />添加应用</button>
          </div>

        </div>

        <div class="line" style="margin: 8px 0">
          <input v-model="appSearch" placeholder="搜索进程名或出口…" style="max-width: 280px; margin-top: 0" @input="appPage = 0" />
          <small>共 {{ filteredApps.length }} 条 · 优先于普通 TUN 域名规则</small>
        </div>

        <p v-if="!plan.groups.length">请先添加策略组。</p>
        <div class="scroll-box">
          <div v-for="{ a, i } in filteredApps.slice(appPage * 15, appPage * 15 + 15)" :key="i" class="appRoute">
            <label class="switch-label"><component is="NSwitch" v-if="desktop" v-model:value="a.enabled" size="small" aria-label="启用应用" /><input v-else type="checkbox" v-model="a.enabled" aria-label="启用应用" /><span>{{ a.enabled ? "启用" : "停用" }}</span></label>
            <input v-model.trim="a.process" placeholder="例：app.exe" aria-label="进程名" />
            <select v-model="a.group" aria-label="应用出口"><option v-for="g in plan.groups" :key="g.name" :value="g.name">{{ g.name }}</option></select>
            <button class="icon-btn danger" title="移除应用" @click="plan.apps?.splice(i, 1)"><Trash2 :size="13" /></button>
          </div>

        </div>

        <div v-if="filteredApps.length > 15" class="actions" style="justify-content: flex-end">
          <button :disabled="appPage === 0" @click="appPage--">上一页</button>
          <small style="padding: 0 6px">第 {{ appPage + 1 }} / {{ Math.ceil(filteredApps.length / 15) }} 页</small>
          <button :disabled="(appPage + 1) * 15 >= filteredApps.length" @click="appPage++">下一页</button>
        </div>

      </section>
    </template>


    <div v-if="dirty" class="sticky-bar">
      <span class="sticky-msg">{{ desktop ? "有未保存的分流修改" : "有未应用的分流修改" }}</span>
      <div class="bar">
        <button v-if="info.shared" @click="template(info.shared)">放弃编辑</button>
        <button v-if="desktop && !state.readOnly" @click="saveDirect">保存</button>
        <button v-if="desktop && !state.readOnly && !state.demo && state.core?.online" class="primary" @click="saveAndApply">保存并应用</button>
        <button v-else-if="!desktop" class="primary" @click="inspect">预览与校验</button>
      </div>

    </div>

    <!-- 策略组编辑抽屉 -->
    <div v-if="editGroupIdx !== null && plan.groups[editGroupIdx]" class="drawer-backdrop" @click.self="editGroupIdx = null">
      <div class="drawer entry" role="dialog" aria-modal="true">
        <div class="drawer-head">
          <h2>编辑策略组 · {{ plan.groups[editGroupIdx].name }}</h2>
          <button class="icon-btn" @click="editGroupIdx = null">×</button>
        </div>

        <div class="drawer-body">
          <div class="fields">
            <label>组名<input :value="plan.groups[editGroupIdx].name" @change="rename(plan.groups[editGroupIdx], $event)" /></label>
            <label>订阅<component is="NSelect" v-if="desktop" :value="plan.groups[editGroupIdx].feed" filterable :options="enabled.map(f=>({label:f.name,value:f.id}))" @update:value="setFeed(plan.groups[editGroupIdx],$event)" /><select v-else v-model="plan.groups[editGroupIdx].feed" @change="choose(plan.groups[editGroupIdx])"><option v-for="f in enabled" :key="f.id" :value="f.id">{{ f.name }}</option></select></label>
            <label>默认节点<component is="NSelect" v-if="desktop" v-model:value="plan.groups[editGroupIdx].node" filterable :options="sortedCandidates(plan.groups[editGroupIdx]).map(n=>({label:nodeLabel(n.name),value:n.name}))" placeholder="搜索节点" /><select v-else v-model="plan.groups[editGroupIdx].node"><option v-for="n in sortedCandidates(plan.groups[editGroupIdx])" :key="n.name" :value="n.name">{{ nodeLabel(n.name) }}</option></select></label>
            <label>候选筛选（可选）<input v-model="plan.groups[editGroupIdx].filter" placeholder="关键词用 | 分隔，精确名称以 = 开头" @input="choose(plan.groups[editGroupIdx])" /></label>
          </div>

          <div class="line" style="margin-top: 8px">
            <small>当前共 {{ candidates(plan.groups[editGroupIdx]).length }} 个匹配候选节点。</small>
            <div class="bar" v-if="!state.demo && state.core?.online">
              <label class="switch-label" style="font-size: 12px"><input type="checkbox" v-model="sortByDelay" /><span>按延迟排序</span></label>
              <button :disabled="batchDelayLoading" @click="runBatchDelay(plan.groups[editGroupIdx])">{{ batchDelayLoading ? "测速中…" : "批量测速" }}</button>
            </div>
          </div>

        </div>

        <div class="drawer-foot">
          <button class="danger" @click="plan.groups.splice(editGroupIdx, 1); editGroupIdx = null;">移除该策略组</button>
          <button class="primary" @click="editGroupIdx = null">完成</button>
        </div>

      </div>

    </div>


    <!-- 专用端口编辑抽屉 -->
    <div v-if="editPortIdx !== null && plan.ports[editPortIdx]" class="drawer-backdrop" @click.self="editPortIdx = null">
      <div class="drawer entry" role="dialog" aria-modal="true">
        <div class="drawer-head">
          <h2>编辑专用端口 · {{ plan.ports[editPortIdx].name }}</h2>
          <button class="icon-btn" @click="editPortIdx = null">×</button>
        </div>

        <div class="drawer-body">
          <div class="fields">
            <label>名称<input v-model.trim="plan.ports[editPortIdx].name" /></label>
            <label>端口<component is="NInputNumber" v-if="desktop" :value="plan.ports[editPortIdx].port" :min="1024" :max="65535" :precision="0" :clearable="false" @update:value="setPort(plan.ports[editPortIdx],$event)" /><input v-else type="number" min="1024" max="65535" :value="plan.ports[editPortIdx].port" @change="changePort(plan.ports[editPortIdx], $event)" /></label>
            <label>模式<select v-model="plan.ports[editPortIdx].split"><option :value="true">规则分流</option><option :value="false">固定出口</option></select></label>
            <label>默认出口<component is="NSelect" v-if="desktop" v-model:value="plan.ports[editPortIdx].group" filterable :options="targets.map(value=>({value,label:value}))" /><select v-else v-model="plan.ports[editPortIdx].group"><option v-for="t in targets" :key="t">{{ t }}</option></select></label>
            <label>出口校验（可选）<input v-model.trim="plan.ports[editPortIdx].region" maxlength="2" placeholder="JP / HK / US" @change="plan.ports[editPortIdx].region = plan.ports[editPortIdx].region?.toUpperCase()" /></label>
          </div>

          <div class="line">
            <span class="addr-chip">127.0.0.1:{{ plan.ports[editPortIdx].port }}<button class="icon-btn" style="border:0;width:20px;height:20px" title="复制地址" @click="copyAddr(plan.ports[editPortIdx].port)"><Copy :size="12" /></button></span>
          </div>

          <div v-if="plan.ports[editPortIdx].split" class="port-rules">
            <div class="rowtop">
              <small>本端口专属域名规则（先于默认出口匹配）</small>
              <button @click="addPortRule(plan.ports[editPortIdx])"><Plus :size="13" />添加域名</button>
            </div>

            <div v-for="{ rule: r, idx: ri } in portRules(plan.ports[editPortIdx].port)" :key="ri" class="port-rule-row">
              <input type="checkbox" v-model="r.enabled" aria-label="启用" />
              <select v-model="r.kind" aria-label="匹配方式">
                <option value="DOMAIN-SUFFIX">后缀</option>
                <option value="DOMAIN">精确</option>
                <option value="DOMAIN-KEYWORD">关键词</option>
              </select>
              <input v-model.trim="r.value" placeholder="example.com" />
              <select v-model="r.group" aria-label="出口"><option v-for="t in targets" :key="t">{{ t }}</option></select>
              <button class="icon-btn danger" title="删除" @click="plan.rules.splice(ri, 1)"><Trash2 :size="13" /></button>
            </div>

          </div>

          <p v-if="checks[plan.ports[editPortIdx].port]" class="notice">{{ checks[plan.ports[editPortIdx].port] }}</p>
        </div>

        <div class="drawer-foot">
          <button class="danger" @click="const p = plan.ports[editPortIdx].port; plan.ports.splice(editPortIdx, 1); plan.rules = plan.rules.filter((r) => r.port !== p); editPortIdx = null;">移除该端口</button>
          <button class="primary" @click="editPortIdx = null">完成</button>
        </div>

      </div>

    </div>

  </div>

    <div v-if="procOpen" class="drawer-backdrop" @click.self="procOpen = false">
      <div class="drawer entry" role="dialog" aria-modal="true">
        <div class="drawer-head">
          <h2>选择运行中进程</h2>
          <button class="icon-btn" @click="procOpen = false">×</button>
        </div>
        <div class="drawer-body">
          <div class="line" style="margin-bottom: 10px; gap: 8px">
            <input v-model="procSearch" placeholder="搜索进程名…" style="flex: 1; margin-top: 0" />
            <button :disabled="procLoading" @click="loadProcesses">{{ procLoading ? "读取中…" : "刷新" }}</button>
          </div>
          <label style="margin-bottom: 10px">目标策略组
            <select v-model="procGroup">
              <option v-for="g in plan.groups" :key="g.name" :value="g.name">{{ g.name }}</option>
            </select>
          </label>
          <div style="flex: 1; overflow: auto; max-height: calc(100vh - 280px); border: 1px solid var(--border); border-radius: 8px; padding: 6px">
            <p v-if="!filteredProcs.length" style="text-align: center; padding: 20px 0">{{ procLoading ? "正在枚举本机进程…" : "没有匹配的运行中进程" }}</p>
            <label
              v-for="p in filteredProcs"
              :key="p.name"
              class="item"
              style="display: flex; align-items: center; justify-content: space-between; gap: 8px; cursor: pointer; margin: 4px 0"
            >
              <span style="display: flex; align-items: center; gap: 8px">
                <input
                  type="checkbox"
                  :checked="procPicked.includes(p.name) || existingAppSet.has(p.name.toLowerCase())"
                  :disabled="existingAppSet.has(p.name.toLowerCase())"
                  @change="toggleProc(p.name)"
                />
                <span class="mono">{{ p.name }}</span>
              </span>
              <span class="tag">{{ existingAppSet.has(p.name.toLowerCase()) ? "已添加" : p.count + " 个实例" }}</span>
            </label>
          </div>
        </div>
        <div class="drawer-foot">
          <button @click="procOpen = false">取消</button>
          <button class="primary" :disabled="!procPicked.length || !procGroup" @click="addPickedProcs">批量添加（{{ procPicked.length }}）</button>
        </div>
      </div>
    </div>

    <!-- 添加应用抽屉 -->
    <div v-if="addAppOpen" class="drawer-backdrop" @click.self="addAppOpen = false">
      <div class="drawer entry" role="dialog" aria-modal="true">
        <div class="drawer-head">
          <h2>添加应用分流</h2>
          <button class="icon-btn" @click="addAppOpen = false">×</button>
        </div>
        <div class="drawer-body">
          <div class="fields">
            <label>进程名<input v-model.trim="newApp.process" placeholder="例：chrome.exe" @keyup.enter="submitNewApp" /></label>
            <label>目标策略组
              <component is="NSelect" v-if="desktop" v-model:value="newApp.group" filterable :options="plan.groups.map(g=>({label:g.name,value:g.name}))" placeholder="选择策略组" />
              <select v-else v-model="newApp.group">
                <option v-for="g in plan.groups" :key="g.name" :value="g.name">{{ g.name }}</option>
              </select>
            </label>
          </div>
          <label class="check" style="margin-top: 12px"><input type="checkbox" v-model="newApp.enabled" />启用该应用规则</label>
        </div>
        <div class="drawer-foot">
          <button @click="addAppOpen = false">取消</button>
          <button class="primary" @click="submitNewApp">添加</button>
        </div>
      </div>
    </div>

    <!-- 生成规则预览宽抽屉 -->
    <div v-if="previewOpen && preview" class="drawer-backdrop" @click.self="previewOpen = false">
      <div class="drawer" role="dialog" aria-modal="true" style="width: min(680px, 92vw)">
        <div class="drawer-head">
          <h2 class="head ok-head" style="margin: 0"><CheckCircle2 :size="17" />配置校验通过</h2>
          <button class="icon-btn" @click="previewOpen = false">×</button>
        </div>
        <div class="drawer-body">
          <p>
            {{ desktop ? "桌面离线预览" : info.demo ? "离线模拟" : "当前档案 " + preview.uid }} ·
            {{ plan.ports.length }} 个入口 · {{ plan.groups.length }} 个策略组 ·
            {{ preview.count }} 个节点引用
          </p>
          <template v-if="desktop">
            <p v-for="w in preview.warnings" :key="w" class="notice warn">{{ w }}</p>
            <p>移动端省略 {{ preview.omitted.join("、") || "无" }}</p>
          </template>
          <p v-else>
            将把候选节点连接参数写入 Clash 当前档案的本地扩展脚本。请勿分享脚本。不会修改订阅源或浏览器配置。
          </p>
          <div style="display: grid; gap: 6px; margin-top: 10px">
            <div v-for="p in plan.ports" :key="p.port" class="item">
              <strong>{{ p.name }}</strong>
              <span class="mono">127.0.0.1:{{ p.port }} → {{ p.group }}</span>
            </div>
            <div v-for="g in plan.groups" :key="g.name" class="item">
              <strong>{{ g.name }} → {{ g.node }}</strong>
              <span>{{ candidates(g).length }} 个候选</span>
            </div>
          </div>
          <div style="margin-top: 12px; max-height: calc(100vh - 340px); overflow-y: auto; display: grid; gap: 4px; padding-right: 2px">
            <code v-for="(line, i) in preview.rules" :key="i">{{ line }}</code>
          </div>
        </div>
        <div class="drawer-foot">
          <button @click="previewOpen = false">关闭</button>
          <button v-if="desktop" @click="finishDesktop(true)">导出移动 YAML</button>
          <button v-if="desktop && !state.readOnly" class="primary" @click="previewOpen = false; saveDirect()">保存到本机</button>
          <button v-else-if="!desktop" class="primary" @click="previewOpen = false; apply()">确认应用</button>
        </div>
      </div>
    </div>
  </template>

<style scoped>
.shared {
  display: grid;
  gap: 14px;
  min-width: 0;
}
.head,
.rowtop,
.bar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.rowtop {
  justify-content: space-between;
}
.head {
  font-size: 14.5px;
  font-weight: 650;
  color: var(--text);
}
.head svg {
  color: var(--primary);
}
.ok-head svg {
  color: var(--ok-text);
}
.bar select {
  margin: 0;
  width: auto;
  padding: 5px 10px;
  font-size: 12.5px;
}
.segmented {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 3px;
  background: var(--surface-2);
  border: 1px solid var(--border);
  border-radius: 8px;
}
.segmented button {
  border: 0;
  background: transparent;
  color: var(--text-2);
  padding: 5px 11px;
  border-radius: 6px;
  font-size: 12.5px;
}
.segmented button.active {
  background: var(--surface);
  color: var(--primary-text);
  box-shadow: var(--shadow-xs);
  font-weight: 600;
}
.live {
  display: grid;
  gap: 10px;
  margin-top: 12px;
  grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
}
.fields {
  display: grid;
  gap: 10px;
  grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
}
.entry {
  border-top: 1px solid var(--border);
  padding: 12px 0;
}
.entry:first-of-type {
  border-top: 0;
}
.rule {
  display: grid;
  grid-template-columns:
    20px 84px 108px minmax(120px, 1fr) minmax(110px, 1fr)
    repeat(3, 30px);
  align-items: center;
  gap: 7px;
  padding: 8px 0;
  border-top: 1px solid var(--border);
}
.rule > * {
  margin: 0;
}
.rule input[type="checkbox"] {
  width: 16px;
  height: 16px;
}
.appRoute {
  display: grid;
  grid-template-columns: 68px minmax(0, 1.6fr) minmax(0, 1fr) 32px;
  gap: 10px;
  align-items: center;
  padding: 9px 0;
  border-top: 1px solid var(--border);
}
.appRoute label {
  display: flex;
  align-items: center;
  gap: 6px;
}
.appRoute input,
.appRoute select {
  margin: 0;
}
.appRoute input[type="checkbox"] {
  width: 15px;
  height: 15px;
}
.sticky-bar {
  position: sticky;
  bottom: 0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 14px;
  background: var(--surface);
  border: 1px solid var(--primary-border);
  border-radius: 10px;
  box-shadow: var(--shadow-md);
}
.sticky-msg {
  font-size: 13px;
  font-weight: 600;
  color: var(--primary-text);
}
@media (max-width: 1040px) {
  .rule {
    display: flex;
    flex-wrap: wrap;
  }
  .rule select,
  .rule input:not([type="checkbox"]) {
    width: 130px;
    flex: 1 1 115px;
  }
  .fields {
    grid-template-columns: 1fr 1fr;
  }
}
</style>
