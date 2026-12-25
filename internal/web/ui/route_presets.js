'use strict';

const ZMRoutePresets = (() => {
  const bundles = {
    vk: { id: 'vk', title: 'VK', category: 'social', domains: ['vk.com', 'vk.ru', 'vkvideo.ru', 'userapi.com', 'vkuseraudio.net', 'vkuservideo.net', 'vkuservideo.com'] },
    youtube: { id: 'youtube', title: 'YouTube', category: 'video', domains: ['youtube.com', 'youtu.be', 'googlevideo.com', 'ytimg.com', 'youtube-nocookie.com', 'youtubei.googleapis.com', 'youtubekids.com'] },
    chatgpt: { id: 'chatgpt', title: 'ChatGPT / OpenAI', category: 'ai', domains: ['chatgpt.com', 'auth.openai.com', 'openai.com', 'oaistatic.com', 'oaiusercontent.com'] },
    claude: { id: 'claude', title: 'Claude', category: 'ai', domains: ['claude.ai', 'claude.com', 'anthropic.com', 'claudeusercontent.com'] },
    gemini: { id: 'gemini', title: 'Gemini', category: 'ai', domains: ['gemini.google.com', 'gemini.google', 'generativelanguage.googleapis.com', 'aistudio.google.com', 'ai.google.dev'] },
    deepseek: { id: 'deepseek', title: 'DeepSeek', category: 'ai', domains: ['deepseek.com'] },
    muse: { id: 'muse', title: 'Muse AI', category: 'ai', domains: ['muse.ai'] },
    perplexity: { id: 'perplexity', title: 'Perplexity', category: 'ai', domains: ['perplexity.ai'] },
    copilot: { id: 'copilot', title: 'Copilot', category: 'ai', domains: ['copilot.microsoft.com', 'copilot.cloud.microsoft'] },
    grok: { id: 'grok', title: 'Grok', category: 'ai', domains: ['grok.com', 'x.ai'] },
    mistral: { id: 'mistral', title: 'Mistral AI', category: 'ai', domains: ['mistral.ai', 'chat.mistral.ai'] },
    qwen: { id: 'qwen', title: 'Qwen', category: 'ai', domains: ['qwen.ai', 'tongyi.com'] },
    kimi: { id: 'kimi', title: 'Kimi', category: 'ai', domains: ['kimi.com', 'moonshot.cn'] },
    openrouter: { id: 'openrouter', title: 'OpenRouter', category: 'ai', domains: ['openrouter.ai'] },
    huggingface: { id: 'huggingface', title: 'Hugging Face', category: 'tools', domains: ['huggingface.co', 'hf.co'] },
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
    dbd: { id: 'dbd', title: 'Dead by Daylight', category: 'games', domains: ['deadbydaylight.com'], apps: ['DeadByDaylight-Win64-Shipping.exe'] },
    dota2: { id: 'dota2', title: 'Dota 2', category: 'games', domains: ['dota2.com'], apps: ['dota2.exe'] },
    cs2: { id: 'cs2', title: 'Counter-Strike 2', category: 'games', domains: ['counter-strike.net'], apps: ['cs2.exe'] },
    fortnite: { id: 'fortnite', title: 'Fortnite', category: 'games', domains: ['fortnite.com'], apps: ['FortniteClient-Win64-Shipping.exe'] },
    apex: { id: 'apex', title: 'Apex Legends', category: 'games', domains: ['apexlegends.com'], apps: ['r5apex.exe'] },
    warframe: { id: 'warframe', title: 'Warframe', category: 'games', domains: ['warframe.com'], apps: ['Warframe.x64.exe'] },
    warthunder: { id: 'warthunder', title: 'War Thunder', category: 'games', domains: ['warthunder.com'], apps: ['aces.exe'] },
    valorant: { id: 'valorant', title: 'VALORANT', category: 'games', domains: ['playvalorant.com'], apps: ['VALORANT-Win64-Shipping.exe'] },
    minecraft: { id: 'minecraft', title: 'Minecraft', category: 'games', domains: ['minecraft.net', 'mojang.com'] },
    wot: { id: 'wot', title: 'World of Tanks', category: 'games', domains: ['worldoftanks.eu', 'worldoftanks.com'] },
    signal: { id: 'signal', title: 'Signal', category: 'messaging', domains: ['signal.org'] },
    slack: { id: 'slack', title: 'Slack', category: 'messaging', domains: ['slack.com', 'slack-edge.com', 'slack-msgs.com'] },
    zoom: { id: 'zoom', title: 'Zoom', category: 'messaging', domains: ['zoom.us', 'zoomcdn.net'] },
    gitlab: { id: 'gitlab', title: 'GitLab', category: 'tools', domains: ['gitlab.com', 'gitlab.io'] },
    npm: { id: 'npm', title: 'npm', category: 'tools', domains: ['npmjs.com', 'npmjs.org'] },
    docker: { id: 'docker', title: 'Docker Hub', category: 'tools', domains: ['docker.com', 'docker.io'] },
    dropbox: { id: 'dropbox', title: 'Dropbox', category: 'cloud', domains: ['dropbox.com', 'dropboxapi.com', 'dropboxusercontent.com'] },
    onedrive: { id: 'onedrive', title: 'OneDrive', category: 'cloud', domains: ['onedrive.live.com', 'onedrive.com'] },
    gdrive: { id: 'gdrive', title: 'Google Drive', category: 'cloud', domains: ['drive.google.com', 'docs.google.com'] },
    proton: { id: 'proton', title: 'Proton Mail', category: 'cloud', domains: ['proton.me', 'protonmail.com'] },
    soundcloud: { id: 'soundcloud', title: 'SoundCloud', category: 'video', domains: ['soundcloud.com', 'sndcdn.com'] },
    deepl: { id: 'deepl', title: 'DeepL', category: 'tools', domains: ['deepl.com'] },
    figma: { id: 'figma', title: 'Figma', category: 'tools', domains: ['figma.com'] },
    notion: { id: 'notion', title: 'Notion', category: 'tools', domains: ['notion.so', 'notion.site'] },
    canva: { id: 'canva', title: 'Canva', category: 'tools', domains: ['canva.com'] },
  };

  const groups = {
    social: { title: 'Социальные сети', bundles: ['vk', 'instagram', 'facebook', 'x', 'reddit', 'tiktok', 'pinterest', 'linkedin'] },
    video: { title: 'Видео и музыка', bundles: ['youtube', 'twitch', 'netflix', 'spotify', 'soundcloud'] },
    ai: { title: 'ИИ-сервисы', bundles: ['chatgpt', 'claude', 'gemini', 'deepseek', 'muse', 'perplexity', 'copilot', 'grok', 'mistral', 'qwen', 'kimi', 'openrouter'] },
    messaging: { title: 'Общение', bundles: ['discord', 'telegram', 'whatsapp', 'signal', 'slack', 'zoom'] },
    gaming: { title: 'Игровые платформы', bundles: ['steam', 'epic', 'roblox'] },
    games: { title: 'Отдельные игры', bundles: ['dbd', 'dota2', 'cs2', 'fortnite', 'apex', 'warframe', 'warthunder', 'valorant', 'minecraft', 'wot'] },
    cloud: { title: 'Облако и почта', bundles: ['dropbox', 'onedrive', 'gdrive', 'proton'] },
    tools: { title: 'Работа и инструменты', bundles: ['github', 'huggingface', 'figma', 'notion', 'canva', 'gitlab', 'npm', 'docker', 'deepl'] },
  };

  const icons = {
    grip: '<circle cx="9" cy="5" r="1"/><circle cx="15" cy="5" r="1"/><circle cx="9" cy="12" r="1"/><circle cx="15" cy="12" r="1"/><circle cx="9" cy="19" r="1"/><circle cx="15" cy="19" r="1"/>',
    edit: '<path d="m4 20 4.5-1 11-11a2.1 2.1 0 0 0-3-3l-11 11L4 20Zm10-13 3 3"/>',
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
    const raw = String(value || '').trim().toLowerCase();
    // Go emits PROCESS-NAME using the executable basename (not its path).
    if (raw.endsWith('.exe')) return raw.split(/[\\/]/).pop();
    return raw.replace(/^\*\./, '').replace(/^\.+|\.+$/g, '');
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

  // Resolve a saved host or executable to its most specific catalog entry.
  // This also groups subdomains such as gateway.discord.com with Discord.
  const targetIndex = new Map();
  for (const [id, bundle] of Object.entries(bundles)) {
    const meta = { id: bundle.category, title: groups[bundle.category].title, bundle: id, bundleTitle: bundle.title };
    for (const target of [...bundle.domains, ...(bundle.apps || [])]) {
      const key = normalizeDomain(target);
      if (!targetIndex.has(key)) targetIndex.set(key, meta);
    }
  }
  function classifyTarget(value) {
    let key = normalizeDomain(value);
    if (!key) return null;
    if (targetIndex.has(key)) return targetIndex.get(key);
    if (!isDomain(key)) return null;
    while (key.includes('.')) {
      key = key.slice(key.indexOf('.') + 1);
      if (targetIndex.has(key)) return targetIndex.get(key);
    }
    return null;
  }

  // Process rules cover dynamic game servers. Zapret's domain rules do not
  // select a process, so only include executable names for VPN or direct.
  function collectTargets(ids, removed = [], target = 'vpn') {
    const targets = collectDomains(ids, removed);
    if (target === 'zapret') return targets;
    const excluded = new Set(removed.map(normalizeDomain));
    const selected = new Set();
    for (const id of ids || []) {
      if (bundles[id]) selected.add(id);
      else if (groups[id]) groups[id].bundles.forEach(key => selected.add(key));
    }
    const seen = new Set(targets);
    for (const id of selected) for (const app of bundles[id].apps || []) {
      const key = normalizeDomain(app);
      if (key && !excluded.has(key) && !seen.has(key)) { seen.add(key); targets.push(key); }
    }
    return targets;
  }

  function isProcess(value) {
    return String(value || '').trim().toLowerCase().endsWith('.exe');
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
      result[bucket] = entries.filter(entry => {
        const key = normalizeDomain(entry.text);
        if (!moving.has(key)) return true;
        // Explicitly moving a name replaces all aliases, even within the
        // target bucket. mergeEntries restores the conservative off-state.
        return bucket === target && !isProcess(key);
      });
    }
    result[target] = mergeEntries(result[target], domains, previous);
    return result;
  }

  // Shared for drag, keyboard and explicit entry moves.  For a process,
  // the user-selected row is authoritative; remove all equivalent aliases
  // because Mihomo cannot distinguish two paths with the same basename.
  function placeEntry(buckets, from, index, to, at = null, after = false) {
    const lanes = ['vpn', 'direct', 'zapret'];
    if (!lanes.includes(from) || !lanes.includes(to) || !Number.isInteger(index)) return null;
    const entry = buckets?.[from]?.[index];
    if (!entry || (at !== null && (!Number.isInteger(at) || !buckets?.[to]?.[at]))) return null;
    if (from === to && (at === null || at === index)) return null;
    const name = normalizeDomain(entry.text), process = isProcess(name);
    if (process && to === 'zapret') return null;
    const next = {};
    let position = 0;
    for (const lane of lanes) {
      next[lane] = (buckets[lane] || []).filter((row, i) => {
        const remove = (lane === from && i === index) || (process && from !== to && normalizeDomain(row.text) === name);
        if (!remove && lane === to && (at === null || i < at || (after && i === at))) position++;
        return !remove;
      }).map(row => ({...row}));
    }
    next[to].splice(position, 0, {...entry});
    return next;
  }

  function parseBuckets(buckets, off) {
    const result = {};
    for (const bucket of ['vpn', 'direct', 'zapret']) {
      const offKey = text => isProcess(text) ? String(text).trim().toLowerCase() : normalizeDomain(text);
      const disabled = new Set(String((off || {})[bucket] || '').split('\n').map(offKey).filter(Boolean));
      const processes = new Map();
      result[bucket] = [];
      for (const text of String((buckets || {})[bucket] || '').split('\n').map(s=>s.trim()).filter(Boolean)) {
        const key = normalizeDomain(text), on = !disabled.has(offKey(text));
        if (isProcess(key)) {
          const previous = processes.get(key);
          // Legacy off-lists were exact text: show the effective route as
          // active if any alias was active. Do not silently drop protection.
          if (previous) { previous.on ||= on; continue; }
          const row = {text,on}; processes.set(key,row); result[bucket].push(row);
        } else result[bucket].push({text,on});
      }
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
      if (!isDomain(wanted) && !isProcess(wanted)) continue;
      for (const bucket of ['vpn', 'direct', 'zapret']) {
        if (bucket === target) continue;
        const entries = buckets && buckets[bucket] || [];
        for (const item of entries) {
          const entry = normalizeDomain(typeof item === 'string' ? item : item.text);
          if (!isDomain(entry) && !isProcess(entry)) continue;
          let kind = '';
          if (wanted === entry) kind = 'exact';
          else if (isDomain(wanted) && isDomain(entry) && (wanted.endsWith('.' + entry) || entry.endsWith('.' + wanted))) kind = 'parent';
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

  return Object.freeze({ bundles, groups, collectDomains, collectTargets, classifyTarget, mergeEntries, moveDomains, placeEntry, parseBuckets, serializeBuckets, findConflicts, normalizeDomain, icon });
})();
window.ZMRoutePresets = ZMRoutePresets;
