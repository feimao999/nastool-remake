package mikan

import (
	"fmt"
	"net/url"
	"strings"
)

// BuildUserscript generates a ready-to-install Tampermonkey script pointing at serverOrigin + apiKey.
func BuildUserscript(serverOrigin, apiKey, customDomain string) string {
	serverOrigin = strings.TrimRight(strings.TrimSpace(serverOrigin), "/")
	if serverOrigin == "" {
		serverOrigin = "http://localhost:3000"
	}
	extraMatch := ""
	if d := strings.TrimSpace(customDomain); d != "" {
		if !strings.Contains(d, "://") {
			d = "https://" + d
		}
		if u, err := url.Parse(d); err == nil && u.Host != "" {
			extraMatch = fmt.Sprintf("// @match        *://%s/*\n", u.Host)
		}
	}
	parsedOrigin, err := url.Parse(serverOrigin)
	connectHost := "*"
	if err == nil && parsedOrigin.Hostname() != "" {
		connectHost = parsedOrigin.Hostname()
	}

	return fmt.Sprintf(`// ==UserScript==
// @name         Nastool Remake - Mikan 一键订阅
// @namespace    https://github.com/feimao999/nastool-remake
// @version      1.2.0
// @description  在 Mikan（蜜柑计划）的 RSS 链接旁添加「+ nastool-R」按钮，一键推送至 Nastool Remake
// @match        https://mikanani.me/*
// @match        https://*.mikanani.me/*
// @match        https://mikanime.tv/*
// @match        https://*.mikanime.tv/*
%s// @grant        GM_xmlhttpRequest
// @connect      %s
// @connect      *
// ==/UserScript==

(function () {
  'use strict';

  const SERVER_URL = %q;
  const API_KEY = %q;

  function showToast(msg, ok) {
    const id = 'nastool-remake-toast';
    const old = document.getElementById(id);
    if (old) old.remove();
    const div = document.createElement('div');
    div.id = id;
    div.textContent = msg;
    Object.assign(div.style, {
      position: 'fixed',
      top: '20px',
      right: '20px',
      zIndex: '999999',
      padding: '10px 16px',
      borderRadius: '10px',
      fontSize: '13px',
      fontWeight: '600',
      color: '#fff',
      background: ok === 'warn' ? '#d97706' : ok ? '#10b981' : '#ef4444',
      boxShadow: '0 8px 24px rgba(0,0,0,0.28)'
    });
    document.body.appendChild(div);
    setTimeout(() => div.remove(), 3500);
  }

  function extractPoster(el) {
    if (!el) return '';
    const bg = el.style && el.style.backgroundImage ? el.style.backgroundImage : '';
    const m = bg.match(/url\(["']?([^"')]+)["']?\)/i);
    if (m && m[1]) return new URL(m[1], location.origin).href;
    const src = el.getAttribute('data-src') || el.getAttribute('src') || '';
    if (src) return new URL(src.split('?')[0], location.origin).href;
    return '';
  }

  function collectContext(rssAnchor) {
    const rssUrl = new URL(rssAnchor.getAttribute('href'), location.origin).href;
    const parsed = new URL(rssUrl);
    const bangumiId = parsed.searchParams.get('bangumiId') || '';
    const subgroupId = parsed.searchParams.get('subgroupid') || '';

    let name = '';
    let subgroupName = '';
    let posterUrl = '';
    let bangumiUrl = bangumiId ? location.origin + '/Home/Bangumi/' + bangumiId : '';

    const detailTitle = document.querySelector('.bangumi-title, p.bangumi-title');
    if (detailTitle) {
      const cloneT = detailTitle.cloneNode(true);
      cloneT.querySelectorAll('a, button, span.nastool-mikan-btn').forEach((n) => n.remove());
      name = (cloneT.textContent || detailTitle.textContent || '').trim();
      const posterEl = document.querySelector('.bangumi-poster');
      posterUrl = extractPoster(posterEl);
    }

    const container = rssAnchor.closest('.subgroup-text, .m-detail-subgroup-title, .table-header, div, li, td, p');
    if (container) {
      const sgLink = container.querySelector('a[href*="/Home/PublishGroup/"]');
      if (sgLink && sgLink.textContent.trim()) {
        subgroupName = sgLink.textContent.trim();
      } else {
        const clone = container.cloneNode(true);
        clone.querySelectorAll('a, button, ul, ol, .dropdown-menu, .popover, .tooltip, script, style').forEach((n) => n.remove());
        const raw = (clone.textContent || '')
          .replace(/(已订阅|订阅设置|订阅语言|仅会显示|不再提示)[\s\S]*$/g, '')
          .replace(/[\[\]【】]/g, '')
          .replace(/\s+/g, ' ')
          .trim();
        if (raw && raw.length < 36) subgroupName = raw;
      }
    }
    if (!subgroupName && subgroupId) {
      const tab = document.querySelector('.subgroup-name[data-anchor*="' + subgroupId + '"], a[data-anchor*="' + subgroupId + '"]');
      if (tab) subgroupName = tab.textContent.trim();
    }

    if (!name) {
      const card = rssAnchor.closest('li, .an-box, tr');
      if (card) {
        const t = card.querySelector('.an-text, a[href*="/Home/Bangumi/"]');
        if (t) name = (t.getAttribute('title') || t.textContent || '').trim();
        posterUrl = extractPoster(card.querySelector('span[data-src], .b-lazy, img'));
      }
    }

    return {
      rssUrl,
      bangumiId,
      subgroupId,
      name,
      subgroupName,
      posterUrl,
      bangumiUrl
    };
  }

  function inject() {
    document.querySelectorAll('a[href*="/RSS/Bangumi?"]').forEach((a) => {
      if (a.dataset.nrInjected === '1') return;
      a.dataset.nrInjected = '1';

      const btn = document.createElement('a');
      btn.href = 'javascript:void(0)';
      btn.textContent = '+ nastool-R';
      Object.assign(btn.style, {
        display: 'inline-block',
        marginLeft: '8px',
        padding: '2px 8px',
        borderRadius: '6px',
        backgroundColor: '#4f46e5',
        color: '#fff',
        fontSize: '12px',
        lineHeight: '18px',
        fontWeight: '600',
        textDecoration: 'none',
        cursor: 'pointer'
      });

      btn.addEventListener('click', (e) => {
        e.preventDefault();
        e.stopPropagation();
        const payload = collectContext(a);
        const orig = btn.textContent;
        btn.textContent = '发送中...';

        GM_xmlhttpRequest({
          method: 'POST',
          url: SERVER_URL + '/api/mikan/push?apikey=' + encodeURIComponent(API_KEY),
          headers: { 'Content-Type': 'application/json' },
          data: JSON.stringify(payload),
          timeout: 20000,
          onload: (res) => {
            try {
              const data = JSON.parse(res.responseText || '{}');
              if (res.status >= 200 && res.status < 300) {
                if (data.duplicate) {
                  btn.textContent = '✓ 已在订阅';
                  btn.style.backgroundColor = '#d97706';
                  showToast(data.message || '该番剧已在订阅中，无需重复添加', 'warn');
                } else {
                  btn.textContent = '✓ 已订阅';
                  btn.style.backgroundColor = '#10b981';
                  showToast(data.message || '已同步到 Nastool Remake Mikan 订阅', true);
                }
              } else {
                btn.textContent = orig;
                showToast('添加失败：' + (data.error || data.message || res.statusText), false);
              }
            } catch (err) {
              btn.textContent = orig;
              showToast('解析响应失败：HTTP ' + res.status, false);
            }
          },
          onerror: () => {
            btn.textContent = orig;
            showToast('无法连接 Nastool Remake：请检查地址 ' + SERVER_URL, false);
          },
          ontimeout: () => {
            btn.textContent = orig;
            showToast('连接 Nastool Remake 超时', false);
          }
        });
      });

      a.insertAdjacentElement('afterend', btn);
    });
  }

  inject();
  new MutationObserver(inject).observe(document.body, { childList: true, subtree: true });
})();
`, extraMatch, connectHost, serverOrigin, apiKey)
}
