<script setup lang="ts">
import { computed, ref, h, onBeforeUnmount, onMounted, watch } from "vue";
import {
  NButton,
  NDataTable,
  NDrawer,
  NDrawerContent,
  NInput,
  NSelect,
  NSwitch,
  NSpace,
  NAlert,
  type DataTableColumns,
  type DataTableRowKey,
} from "naive-ui";
import {
  GripVertical,
  ArrowUp,
  ArrowDown,
  ArrowUpToLine,
  ClipboardPaste,
  Plus,
  Search,
} from "lucide-vue-next";
import { confirmDialog, pushToast } from "./ui";

type Rule = {
  port: number;
  kind: string;
  value: string;
  group: string;
  enabled: boolean;
};
type Row = { rule: Rule; index: number };
const props = defineProps<{
  rules: Rule[];
  targets: string[];
  ports: number[];
  busy: boolean;
  readonly: boolean;
}>();
const emit = defineEmits<{ change: [rules: Rule[]] }>();
const query = ref("");
const group = ref<string | null>(null);
const port = ref<number | null>(null);
const checked = ref<DataTableRowKey[]>([]);
const draft = ref<Rule | null>(null);
const editing = ref(-1);
const dragged = ref<number | null>(null);
const kinds: Record<string, string> = {
  "DOMAIN-SUFFIX": "域名后缀",
  DOMAIN: "精确域名",
  "DOMAIN-KEYWORD": "关键词",
  "IP-CIDR": "IPv4 网段",
  "IP-CIDR6": "IPv6 网段",
  GEOSITE: "GeoSite 集",
};
const placeholderByKind: Record<string, string> = {
  "DOMAIN-SUFFIX": "example.com",
  DOMAIN: "api.example.com",
  "DOMAIN-KEYWORD": "google",
  "IP-CIDR": "10.0.0.0/8",
  "IP-CIDR6": "2001:db8::/32",
  GEOSITE: "openai",
};
function validateValue(kind: string, value: string, portNum: number): string {
  if (!value) return "请输入匹配值";
  if (kind === "IP-CIDR") {
    const m = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})\/(\d{1,2})$/.exec(value);
    if (!m || m.slice(1, 5).some((x) => Number(x) > 255) || Number(m[5]) > 32)
      return "请输入合法的 IPv4 CIDR（如 10.0.0.0/8）";
    return "";
  }
  if (kind === "IP-CIDR6") {
    if (!value.includes(":") || !/^[0-9a-fA-F:]+\/(\d{1,3})$/.test(value))
      return "请输入合法的 IPv6 CIDR（如 2001:db8::/32）";
    const prefix = Number(value.split("/")[1]);
    return prefix <= 128 ? "" : "IPv6 前缀长度须为 0–128";
  }
  if (kind === "GEOSITE") {
    return /^[a-zA-Z0-9][a-zA-Z0-9!@._-]{0,63}$/.test(value)
      ? ""
      : "请输入合法的 GeoSite 名称（如 openai、geolocation-!cn）";
  }
  if (!/^[a-zA-Z0-9][a-zA-Z0-9.-]{0,200}$/.test(value))
    return "请输入域名或关键词，不含通配符和协议前缀";
  if (!portNum && (kind === "DOMAIN-KEYWORD" || !value.includes(".")))
    return "TUN 需要完整域名";
  return "";
}
const bulkOpen = ref(false);
const bulkText = ref("");
const bulkPort = ref(0);
const bulkKind = ref("DOMAIN-SUFFIX");
const bulkGroup = ref("");
const bulkPos = ref<"top" | "bottom">("bottom");
function openBulk() {
  bulkPort.value = port.value ?? props.ports[0] ?? 0;
  bulkKind.value = "DOMAIN-SUFFIX";
  bulkGroup.value = group.value ?? props.targets[0] ?? "";
  bulkText.value = "";
  bulkPos.value = "bottom";
  bulkOpen.value = true;
}
const bulkParsed = computed(() => {
  const valid: Rule[] = [];
  const invalid: string[] = [];
  let dup = 0;
  const seen = new Set(
    props.rules
      .filter((r) => r.enabled)
      .map((r) => `${r.port}:${r.kind}:${r.value.toLowerCase()}`),
  );
  for (const rawLine of bulkText.value.split(/\r?\n/)) {
    let line = rawLine.trim();
    if (!line || line.startsWith("#") || line.startsWith("//")) continue;
    line = line.replace(/,+$/, "").trim();
    let kind = bulkKind.value;
    if (/^https?:\/\//i.test(line)) {
      try {
        line = new URL(line).hostname;
      } catch {}
    } else if (kind.startsWith("DOMAIN") && line.includes("/")) {
      line = line.split("/")[0];
    }
    if (line.startsWith("*.")) {
      line = line.slice(2);
      if (kind.startsWith("DOMAIN")) kind = "DOMAIN-SUFFIX";
    }
    if (kind.startsWith("DOMAIN") && line.includes(":")) {
      line = line.split(":")[0];
    }
    if (kind === "GEOSITE") line = line.toLowerCase();
    const err = validateValue(kind, line, bulkPort.value);
    if (err) {
      invalid.push(line);
      continue;
    }
    const key = `${bulkPort.value}:${kind}:${line.toLowerCase()}`;
    if (seen.has(key)) {
      dup++;
      continue;
    }
    seen.add(key);
    valid.push({
      port: bulkPort.value,
      kind,
      value: line,
      group: bulkGroup.value,
      enabled: true,
    });
  }
  return { valid, invalid, dup };
});
function submitBulk() {
  if (!bulkParsed.value.valid.length || !props.targets.includes(bulkGroup.value)) return;
  const remain = 256 - props.rules.length;
  const toAdd = bulkParsed.value.valid.slice(0, Math.max(0, remain));
  if (!toAdd.length) {
    pushToast("规则数量已达 256 条上限", "err");
    return;
  }
  const next =
    bulkPos.value === "top"
      ? [...toAdd, ...props.rules]
      : [...props.rules, ...toAdd];
  if (apply(next)) {
    pushToast(`已批量添加 ${toAdd.length} 条规则`, "ok");
    bulkOpen.value = false;
    clearFilters();
  }
}
const ports = computed(() =>
  [0, ...props.ports].map((value) => ({
    value,
    label: value ? String(value) : "TUN",
  })),
);
const groups = computed(() =>
  props.targets.map((value) => ({ value, label: value })),
);
const kindsForRule = computed(() =>
  Object.entries(kinds)
    .filter(([key]) => draft.value?.port || key !== "DOMAIN-KEYWORD")
    .map(([value, label]) => ({ value, label })),
);
const filtered = computed(
  () => !!query.value.trim() || port.value !== null || group.value !== null,
);
const locked = computed(() => props.busy || props.readonly);
const rows = computed(() =>
  props.rules
    .map((rule, index) => ({ rule, index }))
    .filter(
      ({ rule: r }) =>
        (group.value === null || r.group === group.value) &&
        (port.value === null || r.port === port.value) &&
        r.value.toLowerCase().includes(query.value.toLowerCase().trim()),
    ),
);
const page = ref(1);
const pageSize = ref(20);
const tableMaxHeight = ref(Math.max(240, window.innerHeight - 370));
function onResize() {
  tableMaxHeight.value = Math.max(240, window.innerHeight - 370);
}
onMounted(() => window.addEventListener("resize", onResize));
onBeforeUnmount(() => window.removeEventListener("resize", onResize));
watch([query, group, port, () => props.rules], () => {
  checked.value = [];
  dragged.value = null;
  const maxPage = Math.max(1, Math.ceil(rows.value.length / pageSize.value));
  if (page.value > maxPage) page.value = maxPage;
});
watch([query, group, port, pageSize], () => {
  page.value = 1;
});
function clearFilters() {
  query.value = "";
  group.value = null;
  port.value = null;
}
function duplicate(r: Rule, index: number, list = props.rules) {
  return (
    r.enabled &&
    list.some(
      (v, i) =>
        i !== index &&
        v.enabled &&
        v.port === r.port &&
        v.kind === r.kind &&
        v.value.toLowerCase() === r.value.toLowerCase(),
    )
  );
}
function apply(next: Rule[]) {
  if (locked.value) return false;
  if (next.some((r, i) => duplicate(r, i, next))) {
    pushToast("同一入口已启用相同的匹配规则，请先处理重复项", "err");
    return false;
  }
  emit("change", next);
  return true;
}
function batch(change: Partial<Rule>) {
  apply(
    props.rules.map((r, i) =>
      checked.value.includes(i) ? { ...r, ...change } : r,
    ),
  );
}
function move(from: number, to: number) {
  if (
    filtered.value ||
    locked.value ||
    from === to ||
    to < 0 ||
    to >= props.rules.length
  )
    return;
  const next = props.rules.slice();
  next.splice(to, 0, ...next.splice(from, 1));
  apply(next);
}
function edit(index = -1) {
  editing.value = index;
  draft.value =
    index < 0
      ? {
          port: port.value ?? props.ports[0] ?? 0,
          kind: "DOMAIN-SUFFIX",
          value: "",
          group: group.value ?? props.targets[0] ?? "",
          enabled: true,
        }
      : { ...props.rules[index] };
}
const problem = computed(() => {
  const r = draft.value;
  if (!r) return "";
  if (!ports.value.some((x) => x.value === r.port))
    return "此入口已移除，请重新选择";
  if (!props.targets.includes(r.group)) return "请指定有效出口";
  const valErr = validateValue(r.kind, r.value, r.port);
  if (valErr) return valErr;
  return duplicate(r, editing.value) ? "此入口已有相同的已启用规则" : "";
});
function save() {
  if (!draft.value || problem.value) return;
  const next = props.rules.slice();
  next[editing.value < 0 ? next.length : editing.value] = { ...draft.value };
  if (apply(next)) {
    draft.value = null;
    clearFilters();
  }
}
async function remove() {
  if (
    await confirmDialog({
      title: "删除这条规则？",
      message: "仅修改当前草稿，保存前可放弃编辑。",
      danger: true,
      confirmText: "删除",
    })
  ) {
    if (apply(props.rules.filter((_, i) => i !== editing.value)))
      draft.value = null;
  }
}
const columns = computed<DataTableColumns<Row>>(() => [
  { type: "selection", width: 36, disabled: () => locked.value },
  {
    title: "顺序",
    key: "order",
    width: 64,
    render: ({ index }) =>
      h(
        "span",
        {
          class: "order-cell",
          draggable: !filtered.value && !locked.value,
          title: filtered.value ? "清除筛选后可调整优先级" : "拖动调整优先级",
          onDragstart: (event: DragEvent) => {
            if (filtered.value || locked.value) {
              event.preventDefault();
              return;
            }
            dragged.value = index;
            event.dataTransfer?.setData("text/plain", String(index));
          },
          onDragend: () => (dragged.value = null),
        },
        [h(GripVertical, { size: 14 }), String(index + 1)],
      ),
  },
  {
    title: "启用",
    key: "enabled",
    width: 58,
    render: ({ index, rule }) =>
      h(NSwitch, {
        size: "small",
        value: rule.enabled,
        disabled: locked.value,
        "aria-label": "启用 " + rule.value,
        onUpdateValue: (enabled: boolean) =>
          apply(
            props.rules.map((r, i) => (index === i ? { ...r, enabled } : r)),
          ),
      }),
  },
  {
    title: "入口",
    key: "port",
    width: 69,
    render: ({ rule }) => rule.port || "TUN",
  },
  {
    title: "匹配",
    key: "kind",
    width: 85,
    render: ({ rule }) => kinds[rule.kind],
  },
  {
    title: "匹配值",
    key: "value",
    minWidth: 160,
    ellipsis: { tooltip: true },
    render: ({ rule }) => rule.value,
  },
  {
    title: "出口",
    key: "group",
    minWidth: 116,
    ellipsis: { tooltip: true },
    render: ({ rule }) => rule.group,
  },
  {
    title: "操作",
    key: "actions",
    width: 142,
    fixed: "right",
    render: ({ index }) =>
      h(NSpace, { size: 6, align: "center" }, () => [
        h(
          NButton,
          {
            text: true,
            type: "primary",
            disabled: locked.value,
            onClick: () => edit(index),
          },
          () => "编辑",
        ),
        h(
          NButton,
          {
            quaternary: true,
            size: "tiny",
            circle: true,
            title: "置顶",
            disabled: locked.value || filtered.value || index === 0,
            onClick: () => move(index, 0),
          },
          () => h(ArrowUpToLine, { size: 14 }),
        ),
        ...[-1, 1].map((dir) =>
          h(
            NButton,
            {
              quaternary: true,
              size: "tiny",
              circle: true,
              title: dir < 0 ? "上移" : "下移",
              disabled:
                locked.value ||
                filtered.value ||
                index + dir < 0 ||
                index + dir >= props.rules.length,
              onClick: () => move(index, index + dir),
            },
            () => h(dir < 0 ? ArrowUp : ArrowDown, { size: 14 }),
          ),
        ),
      ]),
  },
]);
function rowProps({ index }: Row) {
  return {
    onDragover: (e: DragEvent) => {
      if (dragged.value !== null) e.preventDefault();
    },
    onDrop: (e: DragEvent) => {
      if (dragged.value === null) return;
      e.preventDefault();
      move(dragged.value, index);
      dragged.value = null;
    },
  };
}
</script>

<template>
  <h3>
    域名规则 · {{ rows.length }} / {{ rules.length }}
    <NSpace size="small">
      <NButton
        size="small"
        :disabled="locked || rules.length >= 256"
        @click="openBulk"
      >
        <template #icon><ClipboardPaste :size="14" /></template>批量粘贴
      </NButton>
      <NButton
        type="primary"
        size="small"
        :disabled="locked || rules.length >= 256"
        @click="edit()"
      >
        <template #icon><Plus :size="15" /></template>添加规则
      </NButton>
    </NSpace>
  </h3>
  <p>
    同一入口按顺序匹配。{{
      filtered
        ? "筛选时保留原序号，清除筛选后可排序。"
        : "拖动序号或使用箭头调整优先级。"
    }}
  </p>
  <div class="rule-filters">
    <NInput v-model:value="query" clearable placeholder="搜索域名或关键词"
      ><template #prefix><Search :size="15" /></template
    ></NInput>
    <NSelect
      v-model:value="port"
      :options="ports"
      clearable
      placeholder="全部入口"
    />
    <NSelect
      v-model:value="group"
      :options="groups"
      clearable
      filterable
      placeholder="全部出口"
    />
    <NButton :disabled="!filtered" @click="clearFilters">重置</NButton>
  </div>
  <NSpace v-if="checked.length" align="center" style="margin-bottom: 12px">
    <strong>已选 {{ checked.length }} 条</strong>
    <NButton size="small" :disabled="locked" @click="batch({ enabled: true })"
      >批量启用</NButton
    >
    <NButton size="small" :disabled="locked" @click="batch({ enabled: false })"
      >批量停用</NButton
    >
    <NSelect
      style="width: 170px"
      size="small"
      placeholder="批量切换出口"
      :value="null"
      :options="groups"
      :disabled="locked"
      @update:value="batch({ group: $event })"
    />
  </NSpace>
  <NDataTable
    v-model:checked-row-keys="checked"
    size="small"
    :row-key="(r) => r.index"
    :row-props="rowProps"
    :columns="columns"
    :data="rows"
    :scroll-x="740"
    :max-height="tableMaxHeight"
    striped
    :pagination="
      rows.length > pageSize || pageSize !== 20
        ? {
            page,
            pageSize,
            showSizePicker: true,
            pageSizes: [20, 50, 100],
          }
        : false
    "
    @update:page="page = $event"
    @update:page-size="pageSize = $event"
  >
    <template #empty>{{
      filtered ? "没有符合筛选条件的规则" : "还没有域名规则"
    }}</template>
  </NDataTable>
  <NDrawer
    :show="bulkOpen"
    :width="420"
    :mask-closable="true"
    @update:show="bulkOpen = $event"
  >
    <NDrawerContent title="批量粘贴规则" closable>
      <div class="rule-editor">
        <label>接入方式<NSelect v-model:value="bulkPort" :options="ports" /></label>
        <label>匹配方式<NSelect v-model:value="bulkKind" :options="Object.entries(kinds).filter(([k]) => bulkPort || k !== 'DOMAIN-KEYWORD').map(([value, label]) => ({ value, label }))" /></label>
        <label>目标出口<NSelect v-model:value="bulkGroup" filterable :options="groups" /></label>
        <label>插入位置<NSelect v-model:value="bulkPos" :options="[{ value: 'bottom', label: '追加到末尾' }, { value: 'top', label: '插入到顶部（高优先级）' }]" /></label>
        <label>每行一条（自动去注释 / URL / *. 通配符）
          <NInput
            v-model:value="bulkText"
            type="textarea"
            :autosize="{ minRows: 6, maxRows: 12 }"
            :placeholder="placeholderByKind[bulkKind] + '\n# 忽略注释行'"
          />
        </label>
        <NAlert :type="bulkParsed.invalid.length ? 'warning' : 'info'" :show-icon="false">
          有效新增 {{ bulkParsed.valid.length }} 条 · 重复跳过 {{ bulkParsed.dup }} 条 · 无效 {{ bulkParsed.invalid.length }} 条
        </NAlert>
        <NSpace justify="end">
          <NButton @click="bulkOpen = false">取消</NButton>
          <NButton type="primary" :disabled="!bulkParsed.valid.length || !targets.includes(bulkGroup)" @click="submitBulk">
            批量添加（{{ bulkParsed.valid.length }}）
          </NButton>
        </NSpace>
      </div>
    </NDrawerContent>
  </NDrawer>
  <NDrawer
    :show="!!draft"
    :width="396"
    :mask-closable="false"
    @update:show="!$event && (draft = null)"
  >
    <NDrawerContent
      :title="editing < 0 ? '添加规则' : '编辑规则 · ' + (editing + 1)"
      closable
    >
      <div v-if="draft" class="rule-editor">
        <label
          >接入方式<NSelect
            v-model:value="draft.port"
            :options="ports"
            @update:value="
              (v) => {
                if (!v && draft?.kind === 'DOMAIN-KEYWORD')
                  draft.kind = 'DOMAIN-SUFFIX';
              }
            "
        /></label>
        <label
          >匹配方式<NSelect v-model:value="draft.kind" :options="kindsForRule"
        /></label>
        <label
          >匹配值<NInput
            :value="draft.value"
            :placeholder="placeholderByKind[draft.kind] || 'example.com'"
            @update:value="
              (v) => {
                if (draft) draft.value = draft.kind === 'GEOSITE' ? v.trim().toLowerCase() : v.trim();
              }
            "
        /></label>
        <label
          >目标出口<NSelect
            v-model:value="draft.group"
            filterable
            :options="groups"
        /></label>
        <NSpace align="center"
          ><NSwitch v-model:value="draft.enabled" />启用规则</NSpace
        >
        <NAlert v-if="problem && draft.value" type="warning">{{
          problem
        }}</NAlert>
        <p>修改先加入草稿。完成预览后，再保存到本机。</p>
      </div>
      <template #footer>
        <NButton
          v-if="editing >= 0"
          text
          type="error"
          style="margin-right: auto"
          @click="remove"
          >删除规则</NButton
        >
        <NSpace
          ><NButton @click="draft = null">取消</NButton
          ><NButton type="primary" :disabled="!!problem || locked" @click="save"
            >更新草稿</NButton
          ></NSpace
        >
      </template>
    </NDrawerContent>
  </NDrawer>
</template>
<style scoped>
.rule-filters {
  display: grid;
  grid-template-columns: minmax(140px, 2fr) 110px minmax(120px, 1fr) auto;
  gap: 10px;
  margin: 14px 0;
}
.rule-editor {
  display: grid;
  gap: 20px;
  padding-top: 8px;
}
.rule-editor label {
  display: grid;
  gap: 7px;
  font-size: 13px;
}
:deep(.order-cell) {
  display: flex;
  align-items: center;
  color: var(--text-3);
  gap: 3px;
  font-variant-numeric: tabular-nums;
}
:deep(.order-cell[draggable="true"]) {
  cursor: grab;
}
</style>
