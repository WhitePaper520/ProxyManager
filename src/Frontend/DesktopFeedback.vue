<script setup lang="ts">
import { watch } from "vue";
import { NModal, useMessage } from "naive-ui";
import { confirmState, closeConfirm, toasts, dismissToast } from "./ui";

const message = useMessage();
watch(toasts, (items, old) => {
  for (const t of items) {
    if (old.some((item) => item.id === t.id)) continue;
    message.create(t.text, {
      type: t.kind === "ok" ? "success" : t.kind === "err" ? "error" : "info",
      duration: t.kind === "err" ? 0 : 3600,
      closable: true,
      onAfterLeave: () => dismissToast(t.id),
    });
  }
});
</script>
<template>
  <NModal
    preset="dialog"
    :show="!!confirmState"
    :title="confirmState?.title"
    :content="confirmState?.message"
    :type="confirmState?.danger ? 'warning' : 'info'"
    :positive-text="confirmState?.confirmText"
    :negative-text="confirmState?.cancelText"
    :positive-button-props="{
      type: confirmState?.danger ? 'error' : 'primary',
    }"
    :mask-closable="false"
    @positive-click="closeConfirm(true)"
    @negative-click="closeConfirm(false)"
    @close="closeConfirm(false)"
    @esc="closeConfirm(false)"
  />
</template>
