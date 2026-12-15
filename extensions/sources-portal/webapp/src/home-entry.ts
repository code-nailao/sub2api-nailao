import { appearance } from "../../../sources-brand/appearance";

// 两条路由共用 HTML，先确定外观和页面，再加载 Vue 与整页样式。
appearance();
const skeleton = document.getElementById("home-skeleton");
const failure = document.getElementById("home-boot-error");
if (location.pathname === "/admin/home") skeleton?.remove();
else skeleton?.removeAttribute("hidden");

// Vite 会并行预载动态入口的 JS、CSS，任一失败都可以在当前页面重试。
void import("./main").then(({ mounted }) => mounted).then(
  () => failure?.remove(),
  () => {
    skeleton?.remove();
    failure?.classList.add("failed");
  },
);
