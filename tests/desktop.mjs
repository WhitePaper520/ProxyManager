// Exercise the built Vue interface offline. This does not claim native Wails verification.
import { chromium } from "../Frontend/node_modules/playwright/index.mjs";
import { readFileSync } from "node:fs";
import { join, extname } from "node:path";
import assert from "node:assert/strict";

const assets = join(process.cwd(), "Go/cmd/proxymanager/assets");
const sample = JSON.parse(readFileSync("Go/internal/core/sample.json", "utf8"));
const browser = await chromium.launch({ channel: "msedge" });
try {
  for (const mode of ["demo", "empty", "edit", "missing"]) {
    const page = await browser.newPage({ colorScheme: ["empty","edit"].includes(mode) ? "dark" : "light",viewport:mode==="edit"?{width:890,height:600}:{width:1280,height:780} });
    page.setDefaultTimeout(6000);
    const errors = [];
    page.on("pageerror", e => errors.push(e.message));
    await page.route("**/*", route => {
      const url = new URL(route.request().url());
      const path = url.pathname === "/" ? "index.html" : url.pathname.slice(1);
      if (url.origin !== "https://desktop.invalid" || !/^(index\.html|mark\.svg|assets\/[\w.-]+\.(css|js))$/.test(path)) {
        errors.push("Unexpected network call");
        return route.abort();
      }
      return route.fulfill({ path: join(assets, path), contentType: {
        ".html": "text/html; charset=utf-8", ".css": "text/css", ".js": "text/javascript", ".svg": "image/svg+xml"
      }[extname(path)] });
    });
    await page.addInitScript(({mode, sample}) => {
      if (mode === "missing") return;
      const demo = mode === "demo";
      window.reads = 0;
      window.ops = [];
      let ready = mode !== "edit", saved = false;
      window.go = {main: {Desktop: {
        State: async () => ({ demo, ready, fresh: !ready, root: "sample", core: { online: mode === "edit" }, history: [] }),
        Command: async (raw) => {
          const q = JSON.parse(raw);
          if (q.op === "shared-status") return {ports:[]};
          window.ops.push(q.op);
          if (q.op === "shared-apply") {
            window.applied = q;
            if (window.failApply) throw Error("模拟加载失败");
            return {ok:true};
          }
          if (q.op === "pick-pack") return window.ops.filter(op => op === q.op).length === 1 ? null : {name:"example.pm.json",text:"{}"};
          if (q.op === "pick-yaml") return {name:"fixture.yml",text:"proxies: []"};
          if (q.op === "initialize") ready = true;
          else if (q.op === "preview") return {hash:"preview",nodes:sample.feeds[0].nodes};
          else if (q.op === "saveFeed" && q.node === "preview") saved = true;
          else if (q.op === "shared-preview") {
            window.lastPreview = q.plan;
            return {token:"ticket",rules:[],warnings:["静态内网警告"],omitted:[]};
          }
          else if (q.op !== "shared-save") throw Error("Unexpected command");
          return true;
        },
        List: async () => {
          window.reads++;
          return saved ? {...sample,demo:false,revision:7} : demo ? sample : { demo, feeds: [], shared: null, snapshots: [] };
        }
      }}};
    }, {mode, sample});
    await page.goto("https://desktop.invalid/");
    if (mode === "missing") {
      await page.getByText("桌面组件未加载", {exact:false}).waitFor();
    } else {
      if (mode === "edit") await page.getByText("确认创建本机资料库").click();
      await page.getByText(mode === "demo" ? "示例入口" : "桌面程序已就绪").waitFor();
      if (mode === "edit") {
        // 回归验证：系统深色模式下切换到浅色必须真正生效（背景色变为 #f3f5f8）
        assert.equal(await page.evaluate(() => getComputedStyle(document.documentElement).backgroundColor), "rgb(17, 17, 19)");
        await page.locator("nav").getByText("设置").click();
        await page.getByRole("button", { name: "浅色", exact: true }).click();
        assert.equal(await page.evaluate(() => document.documentElement.getAttribute("data-theme")), "light");
        assert.equal(await page.evaluate(() => getComputedStyle(document.documentElement).backgroundColor), "rgb(243, 245, 248)");
        await page.getByRole("button", { name: "备份与移动导出", exact: true }).click();
        assert.equal(await page.locator('input[type=file]').count(),0);
        const pick = page.getByRole("button",{name:"选择备份文件"});
        await pick.click();
        await page.getByText("未选择文件",{exact:true}).waitFor();
        await pick.click();
        await page.getByText("example.pm.json",{exact:true}).waitFor();
        await page.locator("nav").getByText("订阅与节点").click();
        await page.getByRole("button",{name:"添加订阅"}).click();
        await page.getByPlaceholder("例如：常用线路").fill("示例");
        assert.equal(await page.locator('input[type=file]').count(),0);
        await page.getByRole("button",{name:"选择 YAML 文件"}).click();
        await page.waitForFunction(() => document.querySelector("textarea")?.value === "proxies: []");
        await page.getByText("解析预览").click();
        await page.getByText("保存订阅").click();
        await page.locator("nav").getByText("分流配置").click();
        const button = name => page.getByRole("button", {name,exact:true});
        await button("策略组").click();
        await page.locator(".summary-row").getByRole("button", { name: "编辑", exact: true }).first().click();
        await page.locator(".drawer .n-select").first().waitFor();
        await page.locator(".drawer").getByRole("button", { name: "完成", exact: true }).click();
        await button("全局分流").click();
        await page.getByRole("button", { name: /^应用进程/ }).click();
        await page.locator(".appRoute .n-switch").first().waitFor();
        await page.getByRole("button", { name: /^域名规则/ }).click();
        const rules = page.locator(".n-data-table");
        await rules.getByText("disabled.example.org").waitFor();
        const search = page.getByPlaceholder("搜索域名或关键词");
        assert.equal(await page.locator(".content").evaluate(el=>el.scrollWidth <= el.clientWidth+1),true);
        await search.fill("disabled");
        assert.equal(await rules.locator("tbody tr").count(), 1);
        assert.equal(await rules.getByTitle("上移").first().isDisabled(), true);
        await rules.locator("tbody .n-checkbox").first().click();
        await button("批量启用").click();
        await button("重置").click();
        await rules.getByRole("button",{name:"编辑",exact:true}).first().click();
        const drawer = page.locator(".n-drawer");
        await drawer.getByPlaceholder("example.com").fill("edited.example.org");
        await drawer.getByRole("button",{name:"更新草稿"}).click();
        await rules.getByText("edited.example.org").waitFor();
        await rules.getByTitle("下移").first().click();
        await button("添加规则").click();
        await drawer.getByPlaceholder("example.com").fill("edited.example.org");
        await drawer.getByText("此入口已有相同的已启用规则").waitFor();
        assert.equal(await drawer.getByRole("button",{name:"更新草稿"}).isDisabled(), true);
        await drawer.getByRole("button",{name:"取消",exact:true}).click();
        await page.locator("nav").getByText("运行概览").click();
        await page.getByText("放弃未保存的编辑？").waitFor();
        await page.locator(".n-dialog").getByText("取消",{exact:true}).click();
        await page.locator(".n-dialog").waitFor({state:"hidden"});
        const submit = async () => {
          await button("保存并应用").first().click();
          await page.locator(".n-dialog").getByText("保存并应用", {exact:true}).click();
        };
        await page.evaluate(() => { window.failApply = true; });
        await submit();
        await page.getByText(/保存并应用未完成，模拟加载失败/).first().waitFor();
        await rules.getByText("edited.example.org").waitFor();
        await page.evaluate(() => { window.failApply = false; });
        await submit();
        await page.getByText("已保存并应用到 Clash", {exact:true}).first().waitFor();
        const applied = await page.evaluate(() => window.applied);
        assert.equal(applied.revision, 7);
        assert.ok(applied.plan.rules.some(r => r.value === "edited.example.org"));
        // 简化保存流程：直接点「保存」即可保存到本机，无需强制先预览
        await button("保存").first().click();
        await page.waitForFunction(()=>window.reads>=3);
        assert.deepEqual(await page.evaluate(()=>window.ops),["initialize","pick-pack","pick-pack","pick-yaml","preview","saveFeed","shared-apply","shared-apply","shared-save"]);
      }
      if (mode === "demo") {
        for (let i = 0; i < 20; i++) {
          await page.getByRole("button", {name:"刷新",exact:true}).click();
          await page.waitForFunction(n => window.reads === n, i + 2);
        }
        for (const name of ["订阅与节点","分流配置","设置","运行概览"]) {
          await page.locator("nav").getByText(name).click();
          await page.locator("h1").getByText(name).waitFor();
          if (name === "订阅与节点") {
            await page.getByRole("button", { name: "节点管理", exact: true }).click();
            await page.getByPlaceholder("搜索节点、协议、来源").fill("备用 2");
            await page.locator(".n-data-table").getByText("备用 2").waitFor();
            assert.equal(await page.locator(".n-data-table tbody tr").count(),1);
          }
          if (name === "分流配置") await page.getByText("已禁用").waitFor();
          if (name === "设置") await page.getByText("外观与交互").waitFor();
        }
      }
    }
    assert.equal(await page.locator("input[placeholder='配对码']").count(),0);
    assert.deepEqual(errors,[]);
    await page.close();
    console.log("Desktop Vue:", mode, "passed");
  }
} finally { await browser.close(); }
