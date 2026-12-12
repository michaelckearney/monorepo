import { createApp } from "vue";
import App from "./App.vue";
import { applyTheme, builtInThemes } from "@ui/themes";
import "./style.css";

// The shell's pages wear the default theme in the system's appearance: they
// show before any server, and so before any app's theme.
applyTheme(() => builtInThemes[0], () => "system");

createApp(App).mount("#app");
