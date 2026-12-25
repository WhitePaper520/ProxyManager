<script setup lang="ts">
import { computed, h, onBeforeUnmount, onMounted, ref, watch } from "vue";
import {
  NButton,
  NDataTable,
  NInput,
  NTag,
  NSpace,
  type DataTableColumns,
} from "naive-ui";
import { Search } from "lucide-vue-next";

interface Row {
  id: string;
  name: string;
  type?: string;
  feed?: string;
  kind?: string;
  nodes?: unknown[];
  enabled?: boolean;
  status?: string;
}
const props = defineProps<{
  items: Row[];
  nodes?: boolean;
  readonly?: boolean;
  busy: boolean;
}>();
const emit = defineEmits<{
  edit: [row: Row];
  refresh: [row: Row];
  remove: [row: Row];
}>();
const filter = ref("");
const page = ref(1);
const size = ref(15);
const tableMaxHeight = ref(Math.max(260, window.innerHeight - 310));
function onResize() {
  tableMaxHeight.value = Math.max(260, window.innerHeight - 310);
}
onMounted(() => window.addEventListener("resize", onResize));
onBeforeUnmount(() => window.removeEventListener("resize", onResize));
const results = computed(() =>
  props.items.filter((row) =>
    [row.name, row.type, row.feed, row.kind]
      .join(" ")
      .toLowerCase()
      .includes(filter.value.trim().toLowerCase()),
  ),
);
watch([filter, size, () => props.items], () => (page.value = 1));
const columns = computed<DataTableColumns<Row>>(() => {
  const cols: DataTableColumns<Row> = [
    {
      title: props.nodes ? "节点名称" : "订阅名称",
      key: "name",
      sorter: (a, b) => a.name.localeCompare(b.name, "zh-CN"),
      ellipsis: { tooltip: true },
    },
  ];
  if (props.nodes)
    return [
      ...cols,
      {
        title: "协议",
        key: "type",
        width: 108,
        render: (row) =>
          h(
            NTag,
            { size: "small", bordered: false, type: "info" },
            () => row.type,
          ),
      },
      { title: "来源订阅", key: "feed", ellipsis: { tooltip: true } },
    ];
  cols.push(
    {
      title: "来源",
      key: "kind",
      width: 86,
      render: (r) =>
        r.kind === "url" ? "HTTPS" : r.kind === "file" ? "文件" : r.kind,
    },
    { title: "节点", key: "nodes", width: 68, render: (r) => r.nodes?.length },
    {
      title: "状态",
      key: "enabled",
      width: 92,
      render: (r) =>
        h(
          NTag,
          {
            size: "small",
            type: r.enabled ? "success" : "default",
            title: r.status,
          },
          () => (r.enabled ? "已启用" : "已停用"),
        ),
    },
  );
  if (!props.readonly)
    cols.push({
      title: "操作",
      key: "actions",
      width: 168,
      render: (r) =>
        h(NSpace, { size: 12 }, () => [
          h(
            NButton,
            {
              text: true,
              type: "primary",
              disabled: props.busy,
              onClick: () => emit("edit", r),
            },
            () => "编辑",
          ),
          r.kind === "url" &&
            h(
              NButton,
              {
                text: true,
                disabled: props.busy,
                onClick: () => emit("refresh", r),
              },
              () => "立即更新",
            ),
          h(
            NButton,
            {
              text: true,
              type: "error",
              disabled: props.busy,
              onClick: () => emit("remove", r),
            },
            () => "移除",
          ),
        ]),
    });
  return cols;
});
</script>
<template>
  <div class="list-filter">
    <NInput
      v-model:value="filter"
      clearable
      :placeholder="nodes ? '搜索节点、协议、来源' : '搜索订阅名称或类型'"
    >
      <template #prefix><Search :size="15" /></template>
    </NInput>
    <small>共 {{ results.length }} {{ nodes ? "个节点" : "个订阅" }}</small>
  </div>
  <NDataTable
    size="small"
    :columns="columns"
    :data="results"
    :row-key="(r) => JSON.stringify([r.id, r.name])"
    :single-line="true"
    :max-height="tableMaxHeight"
    striped
    :pagination="
      results.length > size || size !== 15
        ? {
            page,
            pageSize: size,
            showSizePicker: true,
            pageSizes: [15, 30, 50, 100],
          }
        : false
    "
    @update:page="page = $event"
    @update:page-size="size = $event"
  >
    <template #empty>{{
      filter ? "没有匹配的结果" : nodes ? "请先导入订阅" : "还没有订阅"
    }}</template>
  </NDataTable>
</template>
<style scoped>
.list-filter {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 14px;
}
.list-filter .n-input {
  max-width: 360px;
}
.list-filter small {
  white-space: nowrap;
}
</style>
