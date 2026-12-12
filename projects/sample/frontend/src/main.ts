import { createApp } from "vue";
import App from "./App.vue";
import { applyTheme, builtInThemes } from "@ui/themes";
import "./style.css";

applyTheme(() => builtInThemes[0], () => "system");
createApp(App).mount("#app");
