import { createApp } from "vue";
import App from "./App.vue";
import "./style.css";

// The shell's pages follow the system's appearance: they show before any
// server, and so before any app's theme.
const dark = matchMedia("(prefers-color-scheme: dark)");
const follow = () => document.documentElement.classList.toggle("dark", dark.matches);
follow();
dark.addEventListener("change", follow);

createApp(App).mount("#app");
