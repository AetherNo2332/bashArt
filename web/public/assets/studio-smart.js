/*!
 * 造境 studio · 画布引导层（Onboarding layer）v2
 * ------------------------------------------------------------
 * 纯前端增强，不改动应用代码、不接管任何快捷键：
 *   1) 首次进入画布的四步引导（只出现一次，可跳过）
 *   2) 空画布时的 ⌘K 提示（指向站点自带的命令面板）
 *   3) 智能降噪：画布上出现节点后，自动弱化活动位与吉祥物
 */
(function () {
    "use strict";
    if (window.__STUDIO_SMART__) return;
    window.__STUDIO_SMART__ = true;

    var HOST_ID = "studio-smart-host";
    var TOUR_KEY = "studio.smart.tour.v2";
    var HINT_KEY = "studio.smart.hint.v2";
    var isMac = /Mac|iPhone|iPad/.test(navigator.platform || "");
    var MOD = isMac ? "⌘" : "Ctrl+";
    var isZh = function () {
        return (document.documentElement.lang || "zh").toLowerCase().indexOf("zh") === 0;
    };
    var T = function (zh, en) {
        return isZh() ? zh : en;
    };

    var host = null;
    var shadow = null;
    var styleEl = null;
    var tour = null;
    var hintEl = null;
    var hintTimer = 0;
    var tipEl = null;
    var tipTimer = 0;
    var observer = null;
    var rafPending = false;
    var lastNodeCount = -1;

    /* ---------------------------------------------------------- 工具 */

    function el(tag, cls, html) {
        var node = document.createElement(tag);
        if (cls) node.className = cls;
        if (html != null) node.innerHTML = html;
        return node;
    }

    function q(sel) {
        return document.querySelector(sel);
    }

    function findButton(rootSel, iconClass) {
        var root = q(rootSel);
        if (!root) return null;
        var svg = root.querySelector("svg." + iconClass) || root.querySelector("." + iconClass);
        return svg ? svg.closest('button, a, [role="button"]') : null;
    }

    function onCanvas() {
        return location.pathname.indexOf("/canvas/") === 0;
    }

    function nodeCount() {
        return document.querySelectorAll(".node-element").length;
    }

    /* ---------------------------------------------------------- 样式 */

    var CSS = [
        ":host{all:initial}",
        "*,*::before,*::after{box-sizing:border-box}",
        ".layer{position:fixed;inset:0;pointer-events:none;z-index:2147483000;",
        'font-family:"PingFang SC","Microsoft YaHei",ui-sans-serif,system-ui,-apple-system,"Segoe UI",sans-serif;',
        "color:var(--foreground,#111827)}",
        ".hint-pill{pointer-events:auto;position:absolute;left:50%;bottom:96px;transform:translate(-50%,8px);",
        "display:flex;align-items:center;gap:8px;padding:7px 10px 7px 12px;border-radius:999px;",
        "background:var(--card,#fff);border:1px solid color-mix(in srgb,currentColor 11%,transparent);backdrop-filter:blur(10px);",
        "box-shadow:0 1px 2px rgba(0,0,0,.05),0 10px 26px rgba(0,0,0,.14);font-size:12px;",
        "color:color-mix(in srgb,currentColor 68%,transparent);opacity:0;transition:opacity .2s ease,transform .2s ease}",
        ".hint-pill.on{opacity:1;transform:translate(-50%,0)}",
        ".hint-pill b{font-weight:600;color:currentColor}",
        ".hint-pill .x{pointer-events:auto;border:0;background:transparent;color:color-mix(in srgb,currentColor 40%,transparent);cursor:pointer;",
        "font-size:14px;line-height:1;padding:2px 4px;border-radius:6px}",
        ".hint-pill .x:hover{background:color-mix(in srgb,currentColor 8%,transparent);color:currentColor}",
        ".tip{pointer-events:auto;position:absolute;left:50%;bottom:96px;transform:translate(-50%,8px);",
        "display:flex;align-items:center;gap:10px;padding:8px 8px 8px 14px;border-radius:14px;",
        "background:var(--card,#fff);border:1px solid color-mix(in srgb,currentColor 11%,transparent);",
        "box-shadow:0 1px 2px rgba(0,0,0,.05),0 14px 34px rgba(0,0,0,.16);font-size:12.5px;",
        "color:color-mix(in srgb,currentColor 72%,transparent);opacity:0;transition:opacity .2s ease,transform .2s ease}",
        ".tip.on{opacity:1;transform:translate(-50%,0)}",
        ".tip strong{font-weight:600;color:currentColor}",
        ".tip .act{border:0;border-radius:8px;background:var(--foreground,#111827);color:var(--background,#fff);",
        "font:inherit;font-size:12px;font-weight:500;padding:6px 10px;cursor:pointer}",
        ".tip .act:hover{opacity:.9}",
        ".tip .later{border:0;background:transparent;color:color-mix(in srgb,currentColor 50%,transparent);",
        "font:inherit;font-size:12px;padding:6px 4px;cursor:pointer}",
        ".tip .later:hover{color:currentColor}",
        ".spot{position:absolute;z-index:1;border-radius:14px;pointer-events:none;",
        "box-shadow:0 0 0 9999px rgba(0,0,0,.46), 0 0 0 2px rgba(255,255,255,.9);",
        "transition:all .24s cubic-bezier(.2,.7,.3,1)}",
        ".tour{pointer-events:auto;position:absolute;z-index:2;width:298px;padding:16px;border-radius:14px;",
        "background:var(--card,#fff);border:1px solid color-mix(in srgb,currentColor 11%,transparent);",
        "box-shadow:0 1px 2px rgba(0,0,0,.06),0 18px 44px rgba(0,0,0,.26);",
        "opacity:0;transform:translateY(6px);transition:opacity .18s ease,transform .18s ease}",
        ".tour.on{opacity:1;transform:none}",
        ".tour .step{font-size:10.5px;letter-spacing:.08em;text-transform:uppercase;color:color-mix(in srgb,currentColor 42%,transparent)}",
        ".tour h3{margin:6px 0 6px;font-size:15px;font-weight:600;letter-spacing:-.01em;color:currentColor}",
        ".tour p{margin:0;font-size:12.5px;line-height:1.65;color:color-mix(in srgb,currentColor 62%,transparent)}",
        ".tour .btns{display:flex;align-items:center;gap:8px;margin-top:14px}",
        ".tour .skip{border:0;background:transparent;color:color-mix(in srgb,currentColor 48%,transparent);font:inherit;font-size:12px;cursor:pointer;padding:6px 2px}",
        ".tour .skip:hover{color:currentColor}",
        ".tour .sp{flex:1}",
        ".tour .next{border:0;border-radius:9px;background:var(--foreground,#111827);color:var(--background,#fff);font:inherit;font-size:12.5px;",
        "font-weight:500;padding:7px 14px;cursor:pointer}",
        ".tour .next:hover{opacity:.9}",
        ".tour .next.ghost{background:color-mix(in srgb,currentColor 8%,transparent);color:currentColor}",
        "@media (max-width:1100px){.tour{display:none}}",
        "@media (prefers-reduced-motion:reduce){.tour,.spot,.hint-pill{transition:none}}",
    ].join("");

    /* ---------------------------------------------------------- 宿主 */

    function ensureHost() {
        if (host && document.documentElement.contains(host)) return;
        host = document.getElementById(HOST_ID);
        if (!host) {
            host = el("div", "");
            host.id = HOST_ID;
            host.style.cssText = "position:fixed;inset:0;pointer-events:none;z-index:2147483000";
            document.body.appendChild(host);
        }
        shadow = host.shadowRoot || host.attachShadow({ mode: "open" });
        if (!styleEl) {
            styleEl = el("style");
            styleEl.textContent = CSS;
            shadow.appendChild(styleEl);
        }
        if (!shadow.querySelector(".layer")) {
            shadow.appendChild(el("div", "layer"));
        }
    }

    function layer() {
        return shadow.querySelector(".layer");
    }

    /* ---------------------------------------------------------- 首次引导 */

    function tourSteps() {
        return [
            {
                target: ".canvas-workspace-rail",
                placement: "right",
                zh: { t: "五个工作区都在左侧", d: "节点、素材库、任务、历史：点一下就在右边展开，画布不会被带走。" },
                en: { t: "Everything lives on the left", d: "Nodes, assets, tasks and history open beside the canvas — your view stays put." },
            },
            {
                resolve: function () {
                    return findButton(".canvas-main-toolbar", "lucide-plus");
                },
                placement: "top",
                zh: { t: "从这里添加节点", d: "文字、分镜、图片、视频都在「+」里；也可以直接双击画布空白处。" },
                en: { t: "Add anything from here", d: "Text, storyboard, image and video all live under “+”. Double-click empty canvas too." },
            },
            {
                target: ".canvas-topbar-view-switch",
                placement: "bottom",
                zh: { t: "画布和资产一键切换", d: "同一个项目的画面与素材，不用跳出工作台。" },
                en: { t: "Canvas ↔ assets in one click", d: "Scenes and media for the same project, without leaving the workspace." },
            },
            {
                target: null,
                placement: "center",
                zh: { t: "更快的方式：" + MOD + "K", d: "按 " + MOD + "K 打开站内搜索，页面、画布、任务、素材都能直达；画布快捷键中心按 ? 查看。" },
                en: { t: "The fast way: " + MOD + "K", d: "Press " + MOD + "K to search pages, canvases, tasks and assets. Press ? for canvas shortcuts." },
            },
        ];
    }

    function startTour() {
        if (window.innerWidth < 1100) return;
        try {
            if (localStorage.getItem(TOUR_KEY) === "done") return;
        } catch (e) {
            return;
        }
        ensureHost();
        if (tour) return;
        tour = el("div", "tour");
        layer().appendChild(tour);
        var spot = el("div", "spot");
        spot.style.opacity = "0";
        layer().appendChild(spot);
        tour._spot = spot;
        tour._steps = tourSteps();
        tour._index = 0;
        showStep(0);
    }

    // 画布界面是异步渲染的：等左栏出现再开始引导，避免定位到屏幕中央。
    function startTourWhenReady(attempt) {
        attempt = attempt || 0;
        if (!onCanvas() || tour) return;
        if (!q(".canvas-workspace-rail")) {
            if (attempt < 30)
                setTimeout(function () {
                    startTourWhenReady(attempt + 1);
                }, 300);
            return;
        }
        startTour();
    }

    function showStep(i) {
        var steps = tour._steps;
        var step = steps[i];
        if (!step) return finishTour(true);
        var target = step.resolve ? step.resolve() : step.target ? q(step.target) : null;
        var spot = tour._spot;
        var lang = isZh() ? step.zh : step.en;

        if (target && target.getBoundingClientRect().width > 0) {
            var r = target.getBoundingClientRect();
            var pad = 8;
            spot.style.opacity = "1";
            spot.style.left = r.left - pad + "px";
            spot.style.top = r.top - pad + "px";
            spot.style.width = r.width + pad * 2 + "px";
            spot.style.height = r.height + pad * 2 + "px";
        } else {
            spot.style.opacity = "0";
        }

        tour.innerHTML =
            '<div class="step">' +
            (i + 1) +
            " / " +
            steps.length +
            "</div>" +
            "<h3>" +
            lang.t +
            "</h3>" +
            "<p>" +
            lang.d +
            "</p>" +
            '<div class="btns">' +
            '<button class="skip" type="button">' +
            T("跳过", "Skip") +
            "</button>" +
            '<span class="sp"></span>' +
            (i > 0 ? '<button class="next ghost" type="button" data-go="prev">' + T("上一步", "Back") + "</button>" : "") +
            '<button class="next" type="button" data-go="next">' +
            (i === steps.length - 1 ? T("开始使用", "Start") : T("下一步", "Next")) +
            "</button>" +
            "</div>";

        tour.querySelector(".skip").onclick = function () {
            finishTour(true);
        };
        tour.querySelector('[data-go="next"]').onclick = function () {
            if (i + 1 >= steps.length) finishTour(true);
            else {
                tour._index = i + 1;
                showStep(i + 1);
            }
        };
        var prev = tour.querySelector('[data-go="prev"]');
        if (prev)
            prev.onclick = function () {
                tour._index = i - 1;
                showStep(i - 1);
            };

        positionTour(target);
        requestAnimationFrame(function () {
            tour.classList.add("on");
        });
    }

    function positionTour(target) {
        var vw = window.innerWidth,
            vh = window.innerHeight;
        var w = 298,
            h = tour.offsetHeight || 190,
            gap = 16;
        var left, top;
        if (!target) {
            left = (vw - w) / 2;
            top = (vh - h) / 2;
        } else {
            var r = target.getBoundingClientRect();
            var place = tour._steps[tour._index].placement;
            if (place === "right") {
                left = r.right + gap;
                top = Math.min(Math.max(16, r.top + 12), vh - h - 16);
            } else if (place === "top") {
                left = Math.min(Math.max(16, r.left + r.width / 2 - w / 2), vw - w - 16);
                top = Math.max(16, r.top - h - gap);
                if (top < 16) {
                    top = r.bottom + gap;
                }
            } else {
                left = Math.min(Math.max(16, r.left + r.width / 2 - w / 2), vw - w - 16);
                top = Math.min(r.bottom + gap, vh - h - 16);
            }
        }
        tour.style.left = left + "px";
        tour.style.top = top + "px";
    }

    function finishTour(done) {
        if (done) {
            try {
                localStorage.setItem(TOUR_KEY, "done");
            } catch (e) {}
        }
        if (tour) {
            var s = tour._spot;
            tour.remove();
            if (s) s.remove();
            tour = null;
        }
        if (done) setTimeout(showHint, 900);
    }

    /* ---------------------------------------------------------- ⌘K 提示 */

    function showHint() {
        if (!onCanvas() || nodeCount() > 0 || tour) return;
        ensureHost();
        if (hintEl) {
            hintEl.remove();
            hintEl = null;
        }
        try {
            if (sessionStorage.getItem(HINT_KEY) === "done") return;
        } catch (e) {}
        hintEl = el("div", "hint-pill");
        hintEl.innerHTML = "<span>" + T("按 <b>" + MOD + "K</b> 搜索页面与操作", "Press <b>" + MOD + "K</b> to search pages and actions") + "</span>" + '<button class="x" type="button" aria-label="' + T("关闭提示", "Dismiss") + '">×</button>';
        layer().appendChild(hintEl);
        hintEl.querySelector(".x").onclick = function (e) {
            e.stopPropagation();
            hideHint(true);
        };
        requestAnimationFrame(function () {
            hintEl.classList.add("on");
        });
        hintTimer = setTimeout(function () {
            hideHint(false);
        }, 9000);
    }

    function hideHint(remember) {
        if (hintTimer) {
            clearTimeout(hintTimer);
            hintTimer = 0;
        }
        if (remember) {
            try {
                sessionStorage.setItem(HINT_KEY, "done");
            } catch (e) {}
        }
        if (!hintEl) return;
        hintEl.classList.remove("on");
        var node = hintEl;
        hintEl = null;
        setTimeout(function () {
            node.remove();
        }, 220);
    }

    /* ---------------------------------------------------------- 情境建议：节点变多时提示自动整理 */

    function maybeSuggestTidy() {
        if (tipEl || tour) return;
        var count = nodeCount();
        if (count < 6) return;
        try {
            if (sessionStorage.getItem("studio.smart.tidy") === "done") return;
            sessionStorage.setItem("studio.smart.tidy", "done");
        } catch (e) {}
        ensureHost();
        tipEl = el("div", "tip");
        tipEl.innerHTML =
            "<span>" +
            T("已经有 " + count + " 个节点了，<strong>要自动整理一下吗？</strong>", count + " nodes on canvas — <strong>tidy them up?</strong>") +
            "</span>" +
            '<button class="act" type="button">' +
            T("自动整理", "Tidy up") +
            "</button>" +
            '<button class="later" type="button">' +
            T("稍后", "Later") +
            "</button>";
        layer().appendChild(tipEl);
        tipEl.querySelector(".act").onclick = function () {
            // 「自动整理」只作用于选中的节点：先全选，再触发整理。
            try {
                document.body.dispatchEvent(
                    new KeyboardEvent("keydown", {
                        key: "a",
                        code: "KeyA",
                        ctrlKey: !isMac,
                        metaKey: isMac,
                        bubbles: true,
                        cancelable: true,
                    }),
                );
            } catch (e) {}
            setTimeout(function () {
                var btn = findButton(".canvas-workspace-zoom-controls", "lucide-layout-template");
                if (btn && !btn.disabled) btn.click();
            }, 120);
            hideTip();
        };
        tipEl.querySelector(".later").onclick = hideTip;
        requestAnimationFrame(function () {
            if (tipEl) tipEl.classList.add("on");
        });
        tipTimer = setTimeout(hideTip, 14000);
    }

    function hideTip() {
        if (tipTimer) {
            clearTimeout(tipTimer);
            tipTimer = 0;
        }
        if (!tipEl) return;
        tipEl.classList.remove("on");
        var node = tipEl;
        tipEl = null;
        setTimeout(function () {
            node.remove();
        }, 220);
    }

    /* ---------------------------------------------------------- 智能降噪 */

    function syncWorkMode() {
        var count = nodeCount();
        if (count === lastNodeCount) return;
        var prev = lastNodeCount;
        lastNodeCount = count;
        var has = count > 0;
        document.documentElement.toggleAttribute("data-studio-has-nodes", has);
        if (has) hideHint(false);
        if (prev >= 0 && prev < 6 && count >= 6) setTimeout(maybeSuggestTidy, 800);
    }

    function scheduleSync() {
        if (rafPending) return;
        rafPending = true;
        requestAnimationFrame(function () {
            rafPending = false;
            if (!onCanvas()) return;
            syncWorkMode();
        });
    }

    /* ---------------------------------------------------------- 生命周期 */

    function mount() {
        ensureHost();
        syncWorkMode();
        setTimeout(function () {
            startTourWhenReady(0);
        }, 900);
        setTimeout(function () {
            showHint();
        }, 2600);
        if (!observer) {
            observer = new MutationObserver(scheduleSync);
            observer.observe(document.body, { childList: true, subtree: true });
        }
    }

    function unmount() {
        finishTour(false);
        hideHint(false);
        hideTip();
        lastNodeCount = -1;
        document.documentElement.removeAttribute("data-studio-has-nodes");
        if (observer) {
            observer.disconnect();
            observer = null;
        }
        if (host && host.parentNode) host.parentNode.removeChild(host);
        host = null;
        shadow = null;
        styleEl = null;
    }

    function syncRoute() {
        if (onCanvas()) {
            if (!host || !document.body.contains(host)) mount();
            else scheduleSync();
        } else if (host) {
            unmount();
        }
    }

    function onKey(e) {
        if (e.key === "Escape" && tour) {
            e.preventDefault();
            finishTour(true);
        }
    }

    function boot() {
        document.addEventListener("keydown", onKey, true);
        window.addEventListener("resize", function () {
            if (tour) {
                var st = tour._steps[tour._index];
                positionTour(st.resolve ? st.resolve() : st.target ? q(st.target) : null);
            }
        });
        window.addEventListener("popstate", function () {
            setTimeout(syncRoute, 60);
        });

        var push = history.pushState,
            replace = history.replaceState;
        history.pushState = function () {
            var r = push.apply(this, arguments);
            setTimeout(syncRoute, 60);
            return r;
        };
        history.replaceState = function () {
            var r = replace.apply(this, arguments);
            setTimeout(syncRoute, 60);
            return r;
        };

        syncRoute();
        setInterval(syncRoute, 1200);
    }

    if (document.readyState === "loading") {
        document.addEventListener("DOMContentLoaded", boot);
    } else {
        boot();
    }
})();
