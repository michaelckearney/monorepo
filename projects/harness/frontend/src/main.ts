import { createApp } from "vue";
import App from "./App.vue";
import { openLinksInBrowser } from "@desktop";
import { followPageLinks } from "./router";
import { wearLook } from "./look";
import "./style.css";

// A link to one of the app's own pages opens it here; every other link
// opens in your browser.
followPageLinks();
openLinksInBrowser();
// The theme and mode you chose in Settings.
wearLook();
createApp(App).mount("#app");
