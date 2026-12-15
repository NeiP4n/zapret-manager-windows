'use strict';

const ZMRoutePresets = (() => {
  const bundles = {
    vk: { id: 'vk', title: 'VK', category: 'social', domains: ['vk.com', 'vk.ru', 'vkvideo.ru', 'userapi.com', 'vkuseraudio.net', 'vkuservideo.net', 'vkuservideo.com'] },
    youtube: { id: 'youtube', title: 'YouTube', category: 'video', domains: ['youtube.com', 'youtu.be', 'googlevideo.com', 'ytimg.com', 'youtube-nocookie.com', 'youtubei.googleapis.com', 'youtubekids.com'] },
    chatgpt: { id: 'chatgpt', title: 'ChatGPT / OpenAI', category: 'ai', domains: ['chatgpt.com', 'auth.openai.com', 'openai.com', 'oaistatic.com', 'oaiusercontent.com'] },
    claude: { id: 'claude', title: 'Claude', category: 'ai', domains: ['claude.ai', 'claude.com', 'anthropic.com', 'claudeusercontent.com'] },
    gemini: { id: 'gemini', title: 'Gemini', category: 'ai', domains: ['gemini.google.com', 'gemini.google', 'generativelanguage.googleapis.com', 'aistudio.google.com', 'ai.google.dev'] },
    deepseek: { id: 'deepseek', title: 'DeepSeek', category: 'ai', domains: ['deepseek.com'] },
    perplexity: { id: 'perplexity', title: 'Perplexity', category: 'ai', domains: ['perplexity.ai'] },
    copilot: { id: 'copilot', title: 'Copilot', category: 'ai', domains: ['copilot.microsoft.com', 'copilot.cloud.microsoft'] },
    grok: { id: 'grok', title: 'Grok', category: 'ai', domains: ['grok.com', 'x.ai'] },
    mistral: { id: 'mistral', title: 'Mistral AI', category: 'ai', domains: ['mistral.ai', 'chat.mistral.ai'] },
    qwen: { id: 'qwen', title: 'Qwen', category: 'ai', domains: ['qwen.ai', 'tongyi.com'] },
    kimi: { id: 'kimi', title: 'Kimi', category: 'ai', domains: ['kimi.com', 'moonshot.cn'] },
    openrouter: { id: 'openrouter', title: 'OpenRouter', category: 'ai', domains: ['openrouter.ai'] },
    huggingface: { id: 'huggingface', title: 'Hugging Face', category: 'ai', domains: ['huggingface.co', 'hf.co'] },
    github: { id: 'github', title: 'GitHub', category: 'tools', domains: ['github.com', 'githubusercontent.com', 'githubassets.com', 'github.dev'] },
    instagram: { id: 'instagram', title: 'Instagram', category: 'social', domains: ['instagram.com', 'threads.net'] },
    facebook: { id: 'facebook', title: 'Facebook', category: 'social', domains: ['facebook.com', 'messenger.com'] },
    x: { id: 'x', title: 'X', category: 'social', domains: ['x.com', 'twitter.com'] },
    reddit: { id: 'reddit', title: 'Reddit', category: 'social', domains: ['reddit.com', 'redd.it', 'redditmedia.com'] },
    tiktok: { id: 'tiktok', title: 'TikTok', category: 'social', domains: ['tiktok.com', 'tiktokcdn.com', 'tiktokv.com', 'byteoversea.com'] },
    pinterest: { id: 'pinterest', title: 'Pinterest', category: 'social', domains: ['pinterest.com', 'pinimg.com'] },
    linkedin: { id: 'linkedin', title: 'LinkedIn', category: 'social', domains: ['linkedin.com', 'licdn.com'] },
    twitch: { id: 'twitch', title: 'Twitch', category: 'video', domains: ['twitch.tv', 'ttvnw.net', 'jtvnw.net'] },
    netflix: { id: 'netflix', title: 'Netflix', category: 'video', domains: ['netflix.com', 'nflxvideo.net', 'nflximg.net'] },
    spotify: { id: 'spotify', title: 'Spotify', category: 'video', domains: ['spotify.com', 'scdn.co'] },
    whatsapp: { id: 'whatsapp', title: 'WhatsApp', category: 'messaging', domains: ['whatsapp.com', 'whatsapp.net'] },
    discord: { id: 'discord', title: 'Discord', category: 'messaging', domains: ['discord.com', 'discord.gg', 'discordapp.com', 'discordapp.net', 'discord.media', 'dis.gd'] },
    telegram: { id: 'telegram', title: 'Telegram', category: 'messaging', domains: ['telegram.org', 't.me', 'telegram.me', 'tdesktop.com', 'telegra.ph', 'telesco.pe', 'cdn-telegram.org', 'telegram-cdn.org'] },
    steam: { id: 'steam', title: 'Steam', category: 'gaming', domains: ['steampowered.com', 'steamcommunity.com', 'steamstatic.com', 'steamcontent.com', 'steamusercontent.com', 'steamserver.net'] },
    epic: { id: 'epic', title: 'Epic Games', category: 'gaming', domains: ['epicgames.com', 'epicgames.dev', 'unrealengine.com'] },
    roblox: { id: 'roblox', title: 'Roblox', category: 'gaming', domains: ['roblox.com', 'rbxcdn.com'] },
    figma: { id: 'figma', title: 'Figma', category: 'tools', domains: ['figma.com'] },
    notion: { id: 'notion', title: 'Notion', category: 'tools', domains: ['notion.so', 'notion.site'] },
    canva: { id: 'canva', title: 'Canva', category: 'tools', domains: ['canva.com'] },
  };

  const groups = {
    social: { title: 'Социальные сети', bundles: ['vk', 'instagram', 'facebook', 'x', 'reddit', 'tiktok', 'pinterest', 'linkedin'] },
    video: { title: 'Видео и музыка', bundles: ['youtube', 'twitch', 'netflix', 'spotify'] },
    ai: { title: 'ИИ-сервисы', bundles: ['chatgpt', 'claude', 'gemini', 'deepseek', 'perplexity', 'copilot', 'grok', 'mistral', 'qwen', 'kimi', 'openrouter'] },
    messaging: { title: 'Общение', bundles: ['discord', 'telegram', 'whatsapp'] },
    gaming: { title: 'Игры', bundles: ['steam', 'epic', 'roblox'] },
    tools: { title: 'Работа и инструменты', bundles: ['github', 'huggingface', 'figma', 'notion', 'canva'] },
  };

  const icons = {
    globe: '<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c2.4 2.5 3.5 5.5 3.5 9s-1.1 6.5-3.5 9c-2.4-2.5-3.5-5.5-3.5-9S9.6 5.5 12 3Z"/>',
    app: '<rect x="3.5" y="4.5" width="17" height="15" rx="2.2"/><path d="M3.5 8h17M7 6.3h.1m3 0h.1"/>',
    shield: '<path d="M12 3 20 6v5.5c0 4.7-3.1 7.8-8 9.5-4.9-1.7-8-4.8-8-9.5V6z"/><path d="m8.5 12 2.2 2.2 4.8-5"/>',
    vpn: '<rect x="4.5" y="10" width="15" height="10.5" rx="2"/><path d="M8 10V7.5a4 4 0 0 1 8 0V10m-4 4v2.5"/>',
    direct: '<path d="M4 12h15m-5-5 5 5-5 5"/>',
    arrow: '<path d="M4 12h15m-5-5 5 5-5 5"/>',
    search: '<circle cx="10.8" cy="10.8" r="6.8"/><path d="m16 16 4.5 4.5"/>',
    plus: '<path d="M12 5v14M5 12h14"/>',
    undo: '<path d="M9 8 4 12l5 4m-4-4h9a6 6 0 0 1 6 6"/>',
    check: '<path d="m5 12.5 4.5 4.5L19 7"/>',
    close: '<path d="m6 6 12 12M18 6 6 18"/>',
    info: '<circle cx="12" cy="12" r="9"/><path d="M12 11v5m0-8h.01"/>',
  };

  function normalizeDomain(value) {
    return String(value || '').trim().toLowerCase().replace(/^\*\./, '').replace(/^\.+|\.+$/g, '');
  }

  function isDomain(value) {
    const domain = normalizeDomain(value);
    return !!domain && !domain.includes('/') && !domain.includes(':') && !domain.endsWith('.exe') && /^[a-z0-9](?:[a-z0-9.-]*[a-z0-9])?$/.test(domain);
  }

  function collectDomains(ids, removed = []) {
    const remove = new Set(removed.map(normalizeDomain));
    const bundleIDs = new Set();
    for (const id of ids || []) {
      if (bundles[id]) bundleIDs.add(id);
      else if (groups[id]) groups[id].bundles.forEach(bundleID => bundleIDs.add(bundleID));
    }
    const seen = new Set(), result = [];
    for (const id of bundleIDs) {
      for (const raw of bundles[id].domains) {
        const domain = normalizeDomain(raw);
        if (!remove.has(domain) && !seen.has(domain)) { seen.add(domain); result.push(domain); }
      }
    }
    return result;
  }

  function mergeEntries(existing, domains, previous = existing) {
    const previousState = new Map();
    for (const entry of previous || []) {
      const key = normalizeDomain(entry.text);
      if (!key) continue;
      const enabled = entry.on !== false;
      previousState.set(key, previousState.has(key) ? previousState.get(key) && enabled : enabled);
    }
    const result = (existing || []).map(entry => ({ text: entry.text, on: entry.on !== false }));
    const seen = new Set(result.map(entry => normalizeDomain(entry.text)));
    for (const domain of domains || []) {
      const key = normalizeDomain(domain);
      if (key && !seen.has(key)) {
        result.push({ text: key, on: previousState.has(key) ? previousState.get(key) : true });
        seen.add(key);
      }
    }
    return result;
  }

  function moveDomains(buckets, target, domains) {
    const moving = new Set((domains || []).map(normalizeDomain).filter(Boolean));
    const previous = Object.values(buckets || {}).flat();
    const result = {};
    for (const bucket of ['vpn', 'direct', 'zapret']) {
      const entries = (buckets && buckets[bucket]) || [];
      result[bucket] = bucket === target ? entries.slice() : entries.filter(entry => !moving.has(normalizeDomain(entry.text)));
    }
    result[target] = mergeEntries(result[target], domains, previous);
    return result;
  }

  function parseBuckets(buckets, off) {
    const result = {};
    for (const bucket of ['vpn', 'direct', 'zapret']) {
      const disabled = new Set(String((off || {})[bucket] || '').split('\n').map(normalizeDomain).filter(Boolean));
      result[bucket] = String((buckets || {})[bucket] || '').split('\n').map(s => s.trim()).filter(Boolean)
        .map(text => ({ text, on: !disabled.has(normalizeDomain(text)) }));
    }
    return result;
  }

  function serializeBuckets(state) {
    const buckets = {}, off = {};
    for (const bucket of ['vpn', 'direct', 'zapret']) {
      const entries = state && state[bucket] || [];
      buckets[bucket] = entries.map(e => e.text).join('\n');
      off[bucket] = entries.filter(e => !e.on).map(e => e.text).join('\n');
    }
    return { buckets, off };
  }

  function findConflicts(domains, buckets, target) {
    const conflicts = [], seen = new Set();
    for (const candidate of domains || []) {
      const wanted = normalizeDomain(candidate);
      if (!isDomain(wanted)) continue;
      for (const bucket of ['vpn', 'direct', 'zapret']) {
        if (bucket === target) continue;
        const entries = buckets && buckets[bucket] || [];
        for (const item of entries) {
          const entry = normalizeDomain(typeof item === 'string' ? item : item.text);
          if (!isDomain(entry)) continue;
          let kind = '';
          if (wanted === entry) kind = 'exact';
          else if (wanted.endsWith('.' + entry) || entry.endsWith('.' + wanted)) kind = 'parent';
          if (!kind) continue;
          const key = `${wanted}\n${bucket}\n${entry}`;
          if (!seen.has(key)) {
            seen.add(key);
            conflicts.push({ domain: wanted, bucket, entry: typeof item === 'string' ? item : item.text, kind });
          }
        }
      }
    }
    return conflicts;
  }

  function icon(name, className = 'zm-route-icon') {
    return `<svg class="${className}" viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${icons[name] || icons.globe}</svg>`;
  }

  return Object.freeze({ bundles, groups, collectDomains, mergeEntries, moveDomains, parseBuckets, serializeBuckets, findConflicts, normalizeDomain, icon });
})();
window.ZMRoutePresets = ZMRoutePresets;
