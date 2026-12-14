import { createApp } from "vue";
import App from "./App.vue";
import { startAppearance } from "@ui/appearance";
import "./style.css";

// The shell's pages wear the theme you chose, which the desktop app keeps.
void startAppearance();

createApp(App).mount("#app");
