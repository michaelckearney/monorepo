import { createApp } from "vue";
import App from "./App.vue";
import { openLinksInBrowser } from "@desktop";
import { applyTheme, builtInThemes } from "@ui/themes";
import "./style.css";

openLinksInBrowser();
// The default theme, light or dark as the system is.
applyTheme(() => builtInThemes[0], () => "system");
createApp(App).mount("#app");
