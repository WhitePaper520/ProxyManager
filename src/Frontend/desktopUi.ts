import {
  createApp,
  defineAsyncComponent,
  defineComponent,
  h,
  computed,
} from "vue";
import {
  NConfigProvider,
  NButton,
  NMenu,
  NStatistic,
  NMessageProvider,
  zhCN,
  dateZhCN,
  darkTheme,
  useOsTheme,
} from "naive-ui";
import App from "./App.vue";
import DesktopFeedback from "./DesktopFeedback.vue";
import { themeMode } from "./ui";

const controls = {
  NButton,
  NMenu,
  NStatistic,
  DesktopFeedback,
  DesktopList: defineAsyncComponent(() => import("./DesktopList.vue")),
  RuleTable: defineAsyncComponent(() => import("./RuleTable.vue")),
  NSelect: defineAsyncComponent(() =>
    import("./editControls").then((m) => m.NSelect),
  ),
  NInputNumber: defineAsyncComponent(() =>
    import("./editControls").then((m) => m.NInputNumber),
  ),
  NSwitch: defineAsyncComponent(() =>
    import("./editControls").then((m) => m.NSwitch),
  ),
};

export function mountDesktop() {
  const root = defineComponent({
    setup() {
      const osTheme = useOsTheme();
      const isDark = computed(
        () =>
          themeMode.value === "dark" ||
          (themeMode.value === "system" && osTheme.value === "dark"),
      );
      const tokens = computed(() => ({
        common: {
          fontFamily: '"Segoe UI", "Microsoft YaHei UI", system-ui, sans-serif',
          fontSize: "13px",
          borderRadius: "8px",
          ...(isDark.value
            ? {
                primaryColor: "#fafafa",
                primaryColorHover: "#e4e4e7",
                primaryColorPressed: "#d4d4d8",
                primaryColorSuppl: "#fafafa",
                bodyColor: "#111113",
                cardColor: "#18181b",
                tableColor: "#18181b",
                tableHeaderColor: "#202024",
                inputColor: "#202024",
                modalColor: "#18181b",
                popoverColor: "#202024",
                borderColor: "#27272a",
                textColorBase: "#f4f4f5",
              }
            : {
                primaryColor: "#18181b",
                primaryColorHover: "#27272a",
                primaryColorPressed: "#09090b",
                primaryColorSuppl: "#18181b",
                bodyColor: "#f3f5f8",
                cardColor: "#ffffff",
                tableColor: "#ffffff",
                tableHeaderColor: "#f7f9fc",
                borderColor: "#e2e6ee",
              }),
        },
        Menu: isDark.value
          ? {
              itemHeight: "36px",
              borderRadius: "8px",
              itemColorActive: "#27272a",
              itemColorActiveHover: "#27272a",
              itemTextColorActive: "#fafafa",
              itemTextColorActiveHover: "#fafafa",
              itemIconColorActive: "#fafafa",
              itemIconColorActiveHover: "#fafafa",
              itemColorHover: "#202024",
              itemTextColor: "#a1a1aa",
              itemIconColor: "#a1a1aa",
            }
          : {
              itemHeight: "36px",
              borderRadius: "8px",
              itemColorActive: "#e4e4e7",
              itemColorActiveHover: "#e4e4e7",
              itemTextColorActive: "#111113",
              itemTextColorActiveHover: "#111113",
              itemIconColorActive: "#111113",
              itemIconColorActiveHover: "#111113",
            },
        Button: isDark.value
          ? {
              textColorPrimary: "#111113",
              textColorHoverPrimary: "#111113",
              textColorPressedPrimary: "#111113",
              textColorFocusPrimary: "#111113",
            }
          : {
              textColorPrimary: "#ffffff",
              textColorHoverPrimary: "#ffffff",
              textColorPressedPrimary: "#ffffff",
              textColorFocusPrimary: "#ffffff",
            },
        Switch: isDark.value
          ? {
              railColorActive: "#fafafa",
              buttonColor: "#111113",
            }
          : {
              railColorActive: "#18181b",
            },
      }));
      return () =>
        h(
          NConfigProvider,
          {
            locale: zhCN,
            dateLocale: dateZhCN,
            themeOverrides: tokens.value,
            theme: isDark.value ? darkTheme : null,
          },
          {
            default: () =>
              h(
                NMessageProvider,
                { max: 3, placement: "bottom-right" },
                { default: () => h(App) },
              ),
          },
        );
    },
  });
  const app = createApp(root);
  for (const [name, component] of Object.entries(controls))
    app.component(name, component);
  app.mount("#app");
}
