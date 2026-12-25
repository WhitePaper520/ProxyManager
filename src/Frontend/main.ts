import { createApp } from "vue";
import App from "./App.vue";
import "./style.css";
import { desktop } from "./api";
if (desktop) {
  import("./desktopUi")
    .then(({ mountDesktop }) => mountDesktop())
    .catch(() => {
      const root = document.getElementById("app");
      if (root) root.textContent = "桌面界面加载失败，请核对安装包后重新启动";
    });
} else createApp(App).mount("#app");
