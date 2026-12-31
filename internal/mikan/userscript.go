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
// @version      1.3.0
// @description  在 Mikan（蜜柑计划，兼容新旧两版界面）的番剧与字幕组旁添加「+ nastool-R」按钮，一键推送至 Nastool Remake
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

  function normalizeUrl(raw) {
    if (!raw) return '';
    try {
      return new URL(raw.split('?')[0], location.origin).href;
    } catch (e) {
      return '';
    }
  }

  function extractPoster(el) {
    if (!el) return '';
    const bg = el.style && el.style.backgroundImage ? el.style.backgroundImage : '';
    const m = bg.match(/url\(["']?([^"')]+)["']?\)/i);
    if (m && m[1]) return normalizeUrl(m[1]);
    const src = el.getAttribute('data-src') || el.getAttribute('src') || '';
    if (src) return normalizeUrl(src);
    if (el.querySelector) {
      const img = el.querySelector('img');
      if (img) {
        const imgSrc = img.getAttribute('data-src') || img.getAttribute('src') || '';
        if (imgSrc) return normalizeUrl(imgSrc);
      }
    }
    return '';
  }

  function getCleanText(el, removeSelector) {
    if (!el) return '';
    const clone = el.cloneNode(true);
    if (removeSelector) {
      clone.querySelectorAll(removeSelector).forEach((n) => n.remove());
    }
    return (clone.textContent || '').replace(/\s+/g, ' ').trim();
  }

  function findCardPoster(bangumiId) {
    if (!bangumiId) return '';
    const card = document.querySelector(
      'li.yz-card[data-bangumiid="' + bangumiId + '"], li.yz-card[data-bangumi-id="' + bangumiId + '"]'
    );
    if (!card) return '';
    return extractPoster(card.querySelector('.yz-poster img, img'));
  }

  function collectContextFromRSS(rssAnchor) {
    const rssUrl = new URL(rssAnchor.getAttribute('href'), location.origin).href;
    const parsed = new URL(rssUrl);
    const bangumiId = parsed.searchParams.get('bangumiId') || parsed.searchParams.get('bangumiid') || '';
    const subgroupId = parsed.searchParams.get('subgroupid') || parsed.searchParams.get('subgroupId') || '';

    let name = '';
    let subgroupName = '';
    let posterUrl = '';
    let bangumiUrl = bangumiId ? location.origin + '/Home/Bangumi/' + bangumiId : '';

    const detailTitle = document.querySelector(
      '.yz-banner h1.yz-t-title, .yz-mbanner h1.yz-t-title, h1.yz-t-title, .bangumi-title, p.bangumi-title'
    );
    if (detailTitle) {
      name = getCleanText(detailTitle, 'a, button, svg, span.nastool-mikan-btn, a.nastool-remake-btn') || (detailTitle.textContent || '').trim();
      const posterEl = document.querySelector('img.yz-banner__poster, img.yz-mbanner__poster, .bangumi-poster');
      posterUrl = extractPoster(posterEl);
    }

    if (subgroupId) {
      const container = rssAnchor.closest('.yz-gsec__head, .yz-gsec, .subgroup-text, .m-detail-subgroup-title, .table-header, div, li, td, p');
      if (container) {
        const sgLink = container.querySelector('.yz-gsec__title a, a[href*="/Home/PublishGroup/"]');
        if (sgLink) {
          subgroupName = getCleanText(sgLink, 'svg');
        } else {
          const gsecTitle = container.querySelector('.yz-gsec__title');
          if (gsecTitle) {
            subgroupName = getCleanText(gsecTitle, 'svg, a.nastool-remake-btn');
          } else {
            const raw = getCleanText(
              container,
              'a, button, ul, ol, svg, time, .dropdown-menu, .popover, .tooltip, script, style'
            )
              .replace(/(已订阅|订阅设置|订阅语言|仅会显示|不再提示)[\s\S]*$/g, '')
              .replace(/[\[\]【】]/g, '')
              .replace(/\s+/g, ' ')
              .trim();
            if (raw && raw.length < 36) subgroupName = raw;
          }
        }
      }
      if (!subgroupName) {
        const yzNav = document.querySelector('a.yz-gnav__item[href="#' + subgroupId + '"]');
        if (yzNav) {
          const span = yzNav.querySelector('span');
          subgroupName = span ? (span.textContent || '').trim() : getCleanText(yzNav, 'time, svg');
        }
      }
      if (!subgroupName) {
        const tab = document.querySelector('.subgroup-name[data-anchor*="' + subgroupId + '"], a[data-anchor*="' + subgroupId + '"]');
        if (tab) subgroupName = (tab.textContent || '').trim();
      }
    }

    if (!name) {
      const card = rssAnchor.closest('li, .an-box, tr');
      if (card) {
        const t = card.querySelector('.yz-card__title, .an-text, a[href*="/Home/Bangumi/"]');
        if (t) name = (t.getAttribute('title') || t.textContent || '').trim();
        posterUrl = extractPoster(card.querySelector('.yz-poster img, span[data-src], .b-lazy, img'));
      }
    }
    if (!posterUrl && bangumiId) {
      posterUrl = findCardPoster(bangumiId);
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

  function collectContextFromYuzuExpand(expandEl, subgroupEl) {
    let bangumiId = (expandEl.getAttribute('data-bangumiid') || expandEl.getAttribute('data-bangumi-id') || '').trim();
    const titleLink = expandEl.querySelector('.yz-expand__title a, a.yz-expand__detail, a[href*="/Home/Bangumi/"]');
    if (!bangumiId && titleLink) {
      const m = (titleLink.getAttribute('href') || '').match(/\/Home\/Bangumi\/(\d+)/i);
      if (m) bangumiId = m[1];
    }
    const nameEl = expandEl.querySelector('.yz-expand__title a, .yz-expand__title');
    const name = nameEl ? (nameEl.textContent || '').trim() : '';
    const posterUrl = findCardPoster(bangumiId);
    const bangumiUrl = bangumiId ? location.origin + '/Home/Bangumi/' + bangumiId : '';

    let subgroupId = '';
    let subgroupName = '';
    if (subgroupEl) {
      subgroupId = (subgroupEl.getAttribute('data-subtitlegroupid') || '').trim();
      const nameSpan = subgroupEl.querySelector('.yz-group__name > span');
      if (nameSpan) {
        subgroupName = (nameSpan.textContent || '').trim();
      } else {
        const nameBtn = subgroupEl.querySelector('.yz-group__name');
        subgroupName = (nameBtn && nameBtn.getAttribute('title')) || getCleanText(nameBtn, '.yz-group__new, svg');
      }
    }

    const rssUrl = bangumiId
      ? location.origin + '/RSS/Bangumi?bangumiId=' + encodeURIComponent(bangumiId) + (subgroupId ? '&subgroupid=' + encodeURIComponent(subgroupId) : '')
      : '';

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

  function createPushButton(getPayload, opts) {
    const options = opts || {};
    const btn = document.createElement('a');
    btn.href = 'javascript:void(0)';
    btn.className = 'nastool-remake-btn';
    btn.textContent = options.compact ? '+ NR' : '+ nastool-R';
    btn.title = '推送至 Nastool Remake 订阅';
    Object.assign(btn.style, {
      display: 'inline-flex',
      alignItems: 'center',
      justifyContent: 'center',
      flexShrink: '0',
      whiteSpace: 'nowrap',
      marginLeft: options.noMargin ? '0' : '8px',
      padding: options.compact ? '2px 7px' : '3px 9px',
      borderRadius: '6px',
      backgroundColor: '#4f46e5',
      color: '#fff',
      fontSize: options.compact ? '11px' : '12px',
      lineHeight: '18px',
      fontWeight: '600',
      textDecoration: 'none',
      cursor: 'pointer'
    });

    btn.addEventListener('click', (e) => {
      e.preventDefault();
      e.stopPropagation();
      const payload = getPayload();
      if (!payload || !payload.rssUrl) {
        showToast('未能识别该条目的 RSS 地址', false);
        return;
      }
      const orig = btn.textContent;
      btn.textContent = options.compact ? '...' : '发送中...';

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
                btn.textContent = options.compact ? '✓ 已在' : '✓ 已在订阅';
                btn.style.backgroundColor = '#d97706';
                showToast(data.message || '该番剧已在订阅中，无需重复添加', 'warn');
              } else {
                btn.textContent = options.compact ? '✓ 已订' : '✓ 已订阅';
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

    return btn;
  }

  function inject() {
    // 1. Classic UI RSS links & Yuzu detail page RSS links (.yz-banner__rss / .yz-gsec__rss)
    document.querySelectorAll('a[href*="/RSS/Bangumi?"]').forEach((a) => {
      if (a.dataset.nrInjected === '1') return;
      a.dataset.nrInjected = '1';

      const inYuzuFlex = !!a.closest('.yz-banner__actions, .yz-gsec__head');
      const btn = createPushButton(() => collectContextFromRSS(a), { noMargin: inYuzuFlex });
      a.insertAdjacentElement('afterend', btn);
    });

    // 2. Yuzu homepage expanded drawer: no RSS links exist in DOM, so inject on header & subgroup rows
    document.querySelectorAll('li.yz-expand').forEach((expandEl) => {
      const head = expandEl.querySelector('.yz-expand__head');
      if (head && head.dataset.nrInjected !== '1') {
        head.dataset.nrInjected = '1';
        const btn = createPushButton(() => collectContextFromYuzuExpand(expandEl, null), { noMargin: true });
        const detailAnchor = head.querySelector('a.yz-expand__detail, .yz-expand__close');
        if (detailAnchor) {
          detailAnchor.insertAdjacentElement('beforebegin', btn);
        } else {
          head.appendChild(btn);
        }
      }

      expandEl.querySelectorAll('li.yz-group[data-subtitlegroupid]').forEach((groupEl) => {
        if (groupEl.dataset.nrInjected === '1') return;
        groupEl.dataset.nrInjected = '1';
        const btn = createPushButton(() => collectContextFromYuzuExpand(expandEl, groupEl), {
          compact: true,
          noMargin: true
        });
        const subBtn = groupEl.querySelector('.yz-group__sub');
        if (subBtn) {
          subBtn.insertAdjacentElement('afterend', btn);
        } else {
          groupEl.appendChild(btn);
        }
      });
    });
  }

  inject();
  new MutationObserver(inject).observe(document.body, { childList: true, subtree: true });
})();
`, extraMatch, connectHost, serverOrigin, apiKey)
}
