import { createApp } from "vue";
import App from "./App.vue";
import { openLinksInBrowser } from "@desktop";
import { followPageLinks } from "./router";
import { applyTheme, builtInThemes } from "@ui/themes";
import "./style.css";

// A link to one of the app's own pages opens it here; every other link
// opens in your browser.
followPageLinks();
openLinksInBrowser();
// The default theme, light or dark as the system is.
applyTheme(() => builtInThemes[0], () => "system");
createApp(App).mount("#app");
