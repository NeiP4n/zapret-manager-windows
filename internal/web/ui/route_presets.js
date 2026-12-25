'use strict';

const ZMRoutePresets = (() => {
  const bundles = {
    vk: { id: 'vk', title: 'VK', category: 'social', domains: ['vk.com', 'vk.ru', 'vkvideo.ru', 'userapi.com', 'vkuseraudio.net', 'vkuseraudio.com', 'vkuservideo.net', 'vkuservideo.com', 'vk-cdn.net', 'vk.me'] },
    youtube: { id: 'youtube', title: 'YouTube', category: 'video', domains: ['youtube.com', 'youtu.be', 'googlevideo.com', 'ytimg.com', 'youtube-nocookie.com', 'youtubei.googleapis.com', 'youtubekids.com', 'ggpht.com', 'youtube.googleapis.com'] },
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
    instagram: { id: 'instagram', title: 'Instagram', category: 'social', domains: ['instagram.com', 'threads.net', 'cdninstagram.com', 'fbcdn.net', 'instagr.am'] },
    facebook: { id: 'facebook', title: 'Facebook', category: 'social', domains: ['facebook.com', 'messenger.com', 'fbcdn.net', 'fbsbx.com', 'fb.com', 'facebook.net'] },
    x: { id: 'x', title: 'X', category: 'social', domains: ['x.com', 'twitter.com', 'twimg.com', 't.co'] },
    reddit: { id: 'reddit', title: 'Reddit', category: 'social', domains: ['reddit.com', 'redd.it', 'redditmedia.com', 'redditstatic.com', 'reddituploads.com'] },
    tiktok: { id: 'tiktok', title: 'TikTok', category: 'social', domains: ['tiktok.com', 'tiktokcdn.com', 'tiktokv.com', 'byteoversea.com', 'tiktokcdn-eu.com', 'tiktokcdn-us.com', 'tiktokv.eu', 'byteimg.com', 'ibytedtos.com', 'ttwstatic.com', 'muscdn.com'] },
    pinterest: { id: 'pinterest', title: 'Pinterest', category: 'social', domains: ['pinterest.com', 'pinimg.com', 'pin.it'] },
    linkedin: { id: 'linkedin', title: 'LinkedIn', category: 'social', domains: ['linkedin.com', 'licdn.com'] },
    twitch: { id: 'twitch', title: 'Twitch', category: 'video', domains: ['twitch.tv', 'ttvnw.net', 'jtvnw.net', 'twitchcdn.net', 'twitchsvc.net', 'ext-twitch.tv'] },
    netflix: { id: 'netflix', title: 'Netflix', category: 'video', domains: ['netflix.com', 'nflxvideo.net', 'nflximg.net', 'netflix.net', 'nflxext.com', 'nflxso.net', 'nflximg.com', 'nflxvideo.com'] },
    spotify: { id: 'spotify', title: 'Spotify', category: 'music', domains: ['spotify.com', 'scdn.co', 'spotifycdn.com', 'spotifycdn.net', 'spoti.fi'] },
    whatsapp: { id: 'whatsapp', title: 'WhatsApp', category: 'messaging', domains: ['whatsapp.com', 'whatsapp.net', 'wa.me'] },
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
    slack: { id: 'slack', title: 'Slack', category: 'messaging', domains: ['slack.com', 'slack-edge.com', 'slack-msgs.com', 'slack-files.com'] },
    zoom: { id: 'zoom', title: 'Zoom', category: 'messaging', domains: ['zoom.us', 'zoomcdn.net', 'zoom.com'] },
    gitlab: { id: 'gitlab', title: 'GitLab', category: 'tools', domains: ['gitlab.com', 'gitlab.io'] },
    npm: { id: 'npm', title: 'npm', category: 'tools', domains: ['npmjs.com', 'npmjs.org', 'registry.npmjs.org'] },
    docker: { id: 'docker', title: 'Docker Hub', category: 'tools', domains: ['docker.com', 'docker.io'] },
    dropbox: { id: 'dropbox', title: 'Dropbox', category: 'cloud', domains: ['dropbox.com', 'dropboxapi.com', 'dropboxusercontent.com'] },
    onedrive: { id: 'onedrive', title: 'OneDrive', category: 'cloud', domains: ['onedrive.live.com', 'onedrive.com'] },
    gdrive: { id: 'gdrive', title: 'Google Drive', category: 'cloud', domains: ['drive.google.com', 'docs.google.com'] },
    proton: { id: 'proton', title: 'Proton Mail', category: 'cloud', domains: ['proton.me', 'protonmail.com'] },
    soundcloud: { id: 'soundcloud', title: 'SoundCloud', category: 'music', domains: ['soundcloud.com', 'sndcdn.com', 'snd.sc'] },
    deepl: { id: 'deepl', title: 'DeepL', category: 'tools', domains: ['deepl.com'] },
    figma: { id: 'figma', title: 'Figma', category: 'tools', domains: ['figma.com'] },
    notion: { id: 'notion', title: 'Notion', category: 'tools', domains: ['notion.so', 'notion.site'] },
    canva: { id: 'canva', title: 'Canva', category: 'tools', domains: ['canva.com'] },
    applemusic: { id: 'applemusic', title: 'Apple Music', category: 'music', domains: ["music.apple.com", "itunes.apple.com", "mzstatic.com"] },
    youtubemusic: { id: 'youtubemusic', title: 'YouTube Music', category: 'music', domains: ["music.youtube.com", "youtube.com", "googlevideo.com", "ytimg.com", "youtubei.googleapis.com", "ggpht.com"] },
    yandexmusic: { id: 'yandexmusic', title: 'Яндекс Музыка', category: 'music', domains: ["music.yandex.ru","music.yandex.by","music.yandex.kz","music.yandex.com","strm.yandex.ru","avatars.mds.yandex.net"] },
    vkmusic: { id: 'vkmusic', title: 'VK Музыка', category: 'music', domains: ["music.vk.com", "vk.com", "vk.ru", "userapi.com", "vkuseraudio.net", "vkuseraudio.com", "vk-cdn.net"] },
    zvuk: { id: 'zvuk', title: 'Звук', category: 'music', domains: ["zvuk.com"] },
    kionmusic: { id: 'kionmusic', title: 'КИОН Музыка', category: 'music', domains: ["music.kion.ru","music.mts.ru","kion.ru","cdn.mts.ru"] },
    deezer: { id: 'deezer', title: 'Deezer', category: 'music', domains: ["deezer.com", "dzcdn.net"] },
    tidal: { id: 'tidal', title: 'TIDAL', category: 'music', domains: ["tidal.com"] },
    bandcamp: { id: 'bandcamp', title: 'Bandcamp', category: 'music', domains: ["bandcamp.com", "bcbits.com"] },
    qobuz: { id: 'qobuz', title: 'Qobuz', category: 'music', domains: ["qobuz.com"] },
    amazonmusic: { id: 'amazonmusic', title: 'Amazon Music', category: 'music', domains: ["music.amazon.com", "amazonmusic.com"] },
    lastfm: { id: 'lastfm', title: 'Last.fm', category: 'music', domains: ["last.fm"] },
    mixcloud: { id: 'mixcloud', title: 'Mixcloud', category: 'music', domains: ["mixcloud.com"] },
    rutracker: { id: 'rutracker', title: 'RuTracker', category: 'archives', domains: ["rutracker.org"] },
    internetarchive: { id: 'internetarchive', title: 'Internet Archive', category: 'archives', domains: ["archive.org"] },
    wikipedia: { id: 'wikipedia', title: 'Википедия', category: 'archives', domains: ["wikipedia.org","upload.wikimedia.org"] },
    vimeo: { id: 'vimeo', title: 'Vimeo', category: 'video', domains: ["vimeo.com", "vimeocdn.com", "vhx.tv"] },
    kick: { id: 'kick', title: 'Kick', category: 'video', domains: ["kick.com"] },
    kinopoisk: { id: 'kinopoisk', title: 'Кинопоиск', category: 'video', domains: ["kinopoisk.ru", "kpcdn.net", "st.kp.yandex.net"] },
    ivi: { id: 'ivi', title: 'Иви', category: 'video', domains: ["ivi.ru","ivi.tv"] },
    rutube: { id: 'rutube', title: 'RUTUBE', category: 'video', domains: ["rutube.ru"] },
    modrinth: { id: 'modrinth', title: 'Modrinth', category: 'mods', domains: ["modrinth.com","cdn.modrinth.com"] },
    curseforge: { id: 'curseforge', title: 'CurseForge', category: 'mods', domains: ["curseforge.com"] },
    nexusmods: { id: 'nexusmods', title: 'Nexus Mods', category: 'mods', domains: ["nexusmods.com"] },
    openstreetmap: { id: 'openstreetmap', title: 'OpenStreetMap', category: 'tools', domains: ["openstreetmap.org"] },
    stackoverflow: { id: 'stackoverflow', title: 'Stack Overflow', category: 'tools', domains: ["stackoverflow.com"] },
    poe: { id: 'poe', title: "Poe", category: 'ai', domains: ["poe.com"], names: ["по","пое аи"] },
    characterai: { id: 'characterai', title: "Character.AI", category: 'ai', domains: ["character.ai"], names: ["характер аи","чарактер аи","чарактер","c ai"] },
    pi: { id: 'pi', title: "Pi (Inflection)", category: 'ai', domains: ["pi.ai"], names: ["пи аи"] },
    notebooklm: { id: 'notebooklm', title: "Gemini Notebook / NotebookLM", category: 'ai', domains: ["notebook.google.com","notebooklm.google.com"], names: ["ноутбук лм","ноутбуклм","гемини ноутбук"], aliases: ["notebooklm.google.com"] },
    runway: { id: 'runway', title: "Runway", category: 'ai', domains: ["runway.com","runwayml.com"], names: ["ранвей","ранвэй"], aliases: ["runwayml.com"] },
    midjourney: { id: 'midjourney', title: "Midjourney", category: 'ai', domains: ["midjourney.com"], names: ["миджорни","миджоурни"] },
    leonardo: { id: 'leonardo', title: "Leonardo.Ai", category: 'ai', domains: ["leonardo.ai"], names: ["леонардо аи"] },
    elevenlabs: { id: 'elevenlabs', title: "ElevenLabs", category: 'ai', domains: ["elevenlabs.io"], names: ["элевенлабс","илевенлабс"] },
    suno: { id: 'suno', title: "Suno", category: 'ai', domains: ["suno.com"], names: ["суно","суно музыка"] },
    udio: { id: 'udio', title: "Udio", category: 'ai', domains: ["udio.com"], names: ["удио"] },
    recraft: { id: 'recraft', title: "Recraft", category: 'ai', domains: ["recraft.ai"], names: ["рекрафт"] },
    cursor: { id: 'cursor', title: "Cursor", category: 'ai', domains: ["cursor.com","cursor.sh","cursor-cdn.com","marketplace.cursorapi.com"], names: ["курсор ии"] },
    replit: { id: 'replit', title: "Replit", category: 'ai', domains: ["replit.com"], names: ["реплит"] },
    bolt: { id: 'bolt', title: "Bolt.new", category: 'ai', domains: ["bolt.new"], names: ["болт ии"] },
    lovable: { id: 'lovable', title: "Lovable", category: 'ai', domains: ["lovable.dev"], names: ["лавабл","ловабл"] },
    krea: { id: 'krea', title: "Krea", category: 'ai', domains: ["krea.ai"], names: ["креа"] },
    v0: { id: 'v0', title: "v0 (Vercel)", category: 'ai', domains: ["v0.app"], names: ["верчел v0","в ноль"] },
    arenaai: { id: 'arenaai', title: "Arena AI / LMArena", category: 'ai', domains: ["arena.ai","lmarena.ai"], names: ["лм арена","чатбот арена"], aliases: ["lmarena.ai"] },
    overwatch: { id: 'overwatch', title: "Overwatch", category: 'games', domains: ["overwatch.blizzard.com"], names: ["овервотч","оверватч"] },
    lol: { id: 'lol', title: "League of Legends", category: 'games', domains: ["leagueoflegends.com"], names: ["лига легенд","лол"] },
    tft: { id: 'tft', title: "Teamfight Tactics", category: 'games', domains: ["teamfighttactics.leagueoflegends.com"], names: ["тфт","тимфайт тактикс"] },
    genshin: { id: 'genshin', title: "Genshin Impact", category: 'games', domains: ["genshin.hoyoverse.com"], names: ["геншин","геншин импакт"] },
    hsr: { id: 'hsr', title: "Honkai: Star Rail", category: 'games', domains: ["hsr.hoyoverse.com","autopatchos.starrails.com"], names: ["хонкай","стар рейл","хср"], apps: ["StarRail.exe"] },
    zzz: { id: 'zzz', title: "Zenless Zone Zero", category: 'games', domains: ["zenless.hoyoverse.com"], names: ["зенлесс","ззз"] },
    wutheringwaves: { id: 'wutheringwaves', title: "Wuthering Waves", category: 'games', domains: ["wutheringwaves.kurogames.com","new-federation.kurogames-global.com"], names: ["вутеринг вейвс","вува"], aliases: ["new-federation.kurogames-global.com"] },
    pathofexile: { id: 'pathofexile', title: "Path of Exile", category: 'games', domains: ["pathofexile.com"], names: ["пое","поэ","патх оф эксайл"] },
    pathofexile2: { id: 'pathofexile2', title: "Path of Exile 2", category: 'games', domains: ["pathofexile2.com"], names: ["пое 2","поэ 2"] },
    tf2: { id: 'tf2', title: "Team Fortress 2", category: 'games', domains: ["teamfortress.com"], names: ["тф2","тим фортресс"] },
    rust: { id: 'rust', title: "Rust", category: 'games', domains: ["rust.facepunch.com"], names: ["раст","раст игра"] },
    gmod: { id: 'gmod', title: "Garry’s Mod", category: 'games', domains: ["gmod.facepunch.com"], names: ["гаррис мод","гаррис мод","гмод"] },
    terraria: { id: 'terraria', title: "Terraria", category: 'games', domains: ["terraria.org"], names: ["террария"] },
    factorio: { id: 'factorio', title: "Factorio", category: 'games', domains: ["factorio.com"], names: ["факторио"] },
    callofduty: { id: 'callofduty', title: "Call of Duty / Warzone", category: 'games', domains: ["callofduty.com"], names: ["колл оф дьюти","варзон"] },
    pubg: { id: 'pubg', title: "PUBG: Battlegrounds", category: 'games', domains: ["pubg.com"], names: ["пабг","пубг"] },
    forza: { id: 'forza', title: "Forza", category: 'games', domains: ["forza.net"], names: ["форза","форца"] },
    osu: { id: 'osu', title: "osu!", category: 'games', domains: ["osu.ppy.sh","assets.ppy.sh"], names: ["осу","оcу"] },
    battlenet: { id: 'battlenet', title: "Battle.net", category: 'gaming', domains: ["battle.net"], names: ["батлнет","баттлнет","близзард"] },
    gog: { id: 'gog', title: "GOG", category: 'gaming', domains: ["gog.com"], names: ["гог"] },
    itchio: { id: 'itchio', title: "itch.io", category: 'gaming', domains: ["itch.io","html.itch.zone"], names: ["итч ио"] },
    eaapp: { id: 'eaapp', title: "EA app", category: 'gaming', domains: ["www.ea.com"], names: ["ea launcher","еа апп"], home: "https://www.ea.com/ea-app" },
    ubisoftconnect: { id: 'ubisoftconnect', title: "Ubisoft Connect", category: 'gaming', domains: ["ubisoftconnect.com"], names: ["юбисофт","убисофт"], home: "https://www.ubisoft.com/en-gb/ubisoft-connect" },
    bluesky: { id: 'bluesky', title: "Bluesky", category: 'social', domains: ["bsky.app", "bsky.social"], names: ["блюскай","блускай"] },
    mastodon: { id: 'mastodon', title: "Mastodon.social", category: 'social', domains: ["mastodon.social"], names: ["мастодон"] },
    matrix: { id: 'matrix', title: "Matrix.org", category: 'messaging', domains: ["matrix.org"], names: ["матрикс","матрица"] },
    element: { id: 'element', title: "Element", category: 'messaging', domains: ["element.io"], names: ["элемент мессенджер"] },
    obsidian: { id: 'obsidian', title: "Obsidian", category: 'tools', domains: ["obsidian.md"], names: ["обсидиан"] },
    todoist: { id: 'todoist', title: "Todoist", category: 'tools', domains: ["todoist.com"], names: ["тудуист"] },
    trello: { id: 'trello', title: "Trello", category: 'tools', domains: ["trello.com"], names: ["трелло"] },
    linear: { id: 'linear', title: "Linear", category: 'tools', domains: ["linear.app"], names: ["линеар"] },
    sentry: { id: 'sentry', title: "Sentry", category: 'tools', domains: ["sentry.io"], names: ["сентри"] },
    vercel: { id: 'vercel', title: "Vercel", category: 'tools', domains: ["vercel.com"], names: ["версел","верчел"] },
    crunchyroll: { id: 'crunchyroll', title: "Crunchyroll", category: 'video', domains: ["crunchyroll.com", "vrv.co"], names: ["кранчиролл","кранчи ролл"] },
    plex: { id: 'plex', title: "Plex", category: 'video', domains: ["plex.tv", "plex.direct"], names: ["плекс"] },
    jellyfin: { id: 'jellyfin', title: "Jellyfin", category: 'video', domains: ["jellyfin.org"], names: ["джеллифайн","джеллифин"] },
    letterboxd: { id: 'letterboxd', title: "Letterboxd", category: 'video', domains: ["letterboxd.com"], names: ["леттербоксд"] },
    goodreads: { id: 'goodreads', title: "Goodreads", category: 'archives', domains: ["goodreads.com"], names: ["гудридс"] },
    patreon: { id: 'patreon', title: "Patreon", category: 'social', domains: ["patreon.com", "patreonusercontent.com"], names: ["патреон"] },
    boosty: { id: 'boosty', title: "Boosty", category: 'social', domains: ["boosty.to"], names: ["бусти"] },
    kofi: { id: 'kofi', title: "Ko-fi", category: 'social', domains: ["ko-fi.com"], names: ["кофи","ко фи"] },
  };

  const groups = {
    social: { title: 'Социальные сети', bundles: ['vk', 'instagram', 'facebook', 'x', 'reddit', 'tiktok', 'pinterest', 'linkedin'] },
    video: { title: 'Видео и стримы', bundles: ['youtube', 'twitch', 'netflix', 'vimeo', 'kick', 'kinopoisk', 'ivi', 'rutube'] },
    music: { title: 'Музыка', bundles: ['spotify','yandexmusic','applemusic','youtubemusic','vkmusic','soundcloud','zvuk','kionmusic','deezer','tidal','bandcamp','qobuz','amazonmusic','lastfm','mixcloud'] },
    archives: { title: 'Архивы и справочники', bundles: ['rutracker','internetarchive','wikipedia'] },
    mods: { title: 'Моды и дополнения', bundles: ['modrinth','curseforge','nexusmods'] },
    ai: { title: 'ИИ-сервисы', bundles: ['chatgpt', 'claude', 'gemini', 'deepseek', 'muse', 'perplexity', 'copilot', 'grok', 'mistral', 'qwen', 'kimi', 'openrouter'] },
    messaging: { title: 'Общение', bundles: ['discord', 'telegram', 'whatsapp', 'signal', 'slack', 'zoom'] },
    gaming: { title: 'Игровые платформы', bundles: ['steam', 'epic', 'roblox'] },
    games: { title: 'Отдельные игры', bundles: ['dbd', 'dota2', 'cs2', 'fortnite', 'apex', 'warframe', 'warthunder', 'valorant', 'minecraft', 'wot'] },
    cloud: { title: 'Облако и почта', bundles: ['dropbox', 'onedrive', 'gdrive', 'proton'] },
    tools: { title: 'Работа и инструменты', bundles: ['github', 'huggingface', 'figma', 'notion', 'canva', 'gitlab', 'npm', 'docker', 'deepl', 'openstreetmap', 'stackoverflow'] },
  };


  // Make a newly declared bundle available in its category automatically.
  for (const [id,b] of Object.entries(bundles)) {
    const group=groups[b.category];
    if(!group)throw Error('Unknown catalog category: '+b.category);
    if(!group.bundles.includes(id))group.bundles.push(id);
  }

  function bundleLinks(id) {
    if(!Object.hasOwn(bundles,id))return {home:'',addresses:[]};
    const b=bundles[id];
    const addresses=[...new Set(b.domains.map(normalizeDomain))]
      .filter(host=>/^(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z0-9][a-z0-9-]*$/i.test(host))
      .map(host=>({host,url:'https://'+host+'/'}));
    const home=typeof b.home==='string' && /^https:\/\/[a-z0-9.-]+(?:\/|$)/i.test(b.home)?b.home:addresses[0]?.url||'';
    return {home,addresses};
  }


  const brandLogoIDs = new Set(["vk","youtube","chatgpt","claude","gemini","deepseek","muse","perplexity","copilot","grok","mistral","qwen","kimi","openrouter","huggingface","github","instagram","facebook","x","reddit","tiktok","pinterest","linkedin","twitch","netflix","spotify","whatsapp","discord","telegram","steam","epic","roblox","dota2","cs2","fortnite","valorant","signal","slack","zoom","gitlab","npm","docker","dropbox","onedrive","gdrive","proton","soundcloud","deepl","figma","notion","applemusic","youtubemusic","vkmusic","deezer","tidal","bandcamp","lastfm","mixcloud","internetarchive","wikipedia","vimeo","kick","kinopoisk","modrinth","curseforge","openstreetmap","stackoverflow","poe","pi","notebooklm","runway","midjourney","elevenlabs","suno","udio","recraft","cursor","replit","lovable","krea","v0","lol","rust","pubg","osu","gog","itchio","eaapp","ubisoftconnect","bluesky","mastodon","matrix","element","obsidian","todoist","trello","linear","sentry","vercel","crunchyroll","plex","jellyfin","letterboxd","goodreads","patreon","boosty","kofi"]);

  // Only service-owned alternatives already represented by these exact names.
  // Never infer that a similarly named domain is a safe mirror.
  const aliases = {
    yandexmusic:['music.yandex.by','music.yandex.kz','music.yandex.com'], kionmusic:['music.mts.ru'], ivi:['ivi.tv'],
    vk:['vk.ru','vkvideo.ru'], youtube:['youtu.be','youtube-nocookie.com','youtubekids.com'],
    chatgpt:['openai.com'], claude:['claude.com'], gemini:['gemini.google','aistudio.google.com','ai.google.dev'],
    qwen:['tongyi.com'], x:['twitter.com'], discord:['discord.gg','discordapp.com','dis.gd'],
    telegram:['t.me','telegram.me','telegra.ph','telesco.pe'], reddit:['redd.it'],
    github:['github.dev'], huggingface:['hf.co'], proton:['protonmail.com'],
    steam:['steamcommunity.com'], gdrive:['docs.google.com'], notion:['notion.site'],
    wot:['worldoftanks.com'], copilot:['copilot.cloud.microsoft'], instagram:['threads.net'],
    facebook:['messenger.com']
  };
  const roles = {
    'vk-cdn.net':'Медиа','vk.me':'Ссылки','vkuseraudio.com':'Аудио',
    'cdninstagram.com':'Видео и фото','fbcdn.net':'Видео и фото','instagr.am':'Ссылки',
    'fbsbx.com':'Медиа и вход','fb.com':'Ссылки','facebook.net':'Служебные адреса',
    'twimg.com':'Видео и фото','t.co':'Короткие ссылки',
    'redditstatic.com':'Статика','reddituploads.com':'Загруженные файлы','pin.it':'Ссылки',
    'tiktokcdn.com':'Видео','tiktokcdn-eu.com':'Видео','tiktokcdn-us.com':'Видео','tiktokv.com':'Видео и API','tiktokv.eu':'Видео и API','byteoversea.com':'Видео и API','byteimg.com':'Изображения','ibytedtos.com':'Данные и медиа','ttwstatic.com':'Статика','muscdn.com':'Видео и аудио',
    'ttvnw.net':'Видео','jtvnw.net':'Видео','twitchcdn.net':'Видео и статика','twitchsvc.net':'API','ext-twitch.tv':'Расширения',
    'nflxvideo.net':'Видео','nflximg.net':'Изображения','netflix.net':'Служебные адреса','nflxext.com':'Скрипты и вход','nflxso.net':'Статика','nflximg.com':'Изображения','nflxvideo.com':'Видео',
    'spotifycdn.com':'Аудио','spotifycdn.net':'Аудио','spoti.fi':'Короткие ссылки',
    'wa.me':'Ссылки','cdn-telegram.org':'Медиа','telegram-cdn.org':'Видео и файлы',
    'slack-files.com':'Файлы и медиа','zoom.com':'Служебные адреса',
    'snd.sc':'Короткие ссылки','itunes.apple.com':'Аудио и API','mzstatic.com':'Медиа и обложки',
    'strm.yandex.ru':'Аудио','avatars.mds.yandex.net':'Изображения','kion.ru':'Кино и аудио','cdn.mts.ru':'Медиа',
    'dzcdn.net':'Аудио','bcbits.com':'Аудио и файлы','amazonmusic.com':'Служебные адреса',
    'vimeocdn.com':'Видео','vhx.tv':'Видео','kpcdn.net':'Изображения и видео','st.kp.yandex.net':'Изображения','vrv.co':'Видео','plex.direct':'Подключение к серверу',
    'bsky.social':'Данные и медиа','patreonusercontent.com':'Файлы и медиа','ggpht.com':'Изображения','youtube.googleapis.com':'API',
    'oaistatic.com':'Статические файлы','oaiusercontent.com':'Загруженные файлы','auth.openai.com':'Вход',
    'claudeusercontent.com':'Файлы','googlevideo.com':'Видео','ytimg.com':'Изображения',
    'youtubei.googleapis.com':'API','generativelanguage.googleapis.com':'API',
    'githubusercontent.com':'Файлы и содержимое репозиториев','githubassets.com':'Статические файлы',
    'discordapp.net':'Файлы и мультимедиа','discord.media':'Мультимедиа','steampowered.com':'Магазин',
    'steamcontent.com':'Загрузки','steamstatic.com':'Статические файлы','dropboxapi.com':'API',
    'dropboxusercontent.com':'Доступ к файлам','scdn.co':'Медиа и статика','nflxvideo.net':'Видео',
    'autopatchos.starrails.com':'Обновления и файлы игры','cursor.sh':'API и вход','cursor-cdn.com':'Файлы обновлений','marketplace.cursorapi.com':'Каталог расширений','assets.ppy.sh':'Статические файлы osu!','html.itch.zone':'HTML5-игры', 'registry.npmjs.org':'Реестр пакетов', 'upload.wikimedia.org':'Изображения', 'cdn.modrinth.com':'Файлы модов'
  };
  const review = {};
  const trustedSources = {
    cursor:'https://cursor.com/docs/enterprise/network-configuration',
    hsr:'https://support.hoyoverse.com/hc/en-us/articles/52306179394073-Resolving-Common-Honkai-Star-Rail-Error-Codes', osu:'https://osu.ppy.sh/wiki/en/Client/Program_files',
    yandexmusic:'https://yandex.ru/legal/music_termsofuse/ru', kionmusic:'https://support.mts.ru/kion_muzika/chto-takoe-kion-muzika/o-servise-kion-muzika',
    modrinth:'https://docs.modrinth.com/api/operations/getprojectversions/', applemusic:'https://music.apple.com/',
    chatgpt:'https://help.openai.com/en/articles/9247338-network-recommendations-for-chatgpt-errors-on-web-and-apps',
    youtube:'https://support.google.com/youtube/answer/171780',
    telegram:'https://telegram.org/blog/unsend-and-usage',
    npm:'https://docs.npmjs.com/using-npm/registry.html/'
  };

  function bundleSections(id) {
    if (!Object.hasOwn(bundles,id)) return [];
    const b=bundles[id], mirror=new Set([...(aliases[id]||[]),...(b.aliases||[])]);
    const rows=(items,app=false)=>items.map(text=>({text,app,role:roles[text]||''}));
    return [
      {id:'main',title:'Основной сайт',entries:rows(b.domains.slice(0,1))},
      {id:'aliases',title:'Альтернативные адреса',entries:rows(b.domains.slice(1).filter(d=>mirror.has(d)))},
      {id:'services',title:'Служебные домены',entries:rows(b.domains.slice(1).filter(d=>!mirror.has(d)))},
      {id:'apps',title:'Программы (.exe)',entries:rows(b.apps||[],true)}
    ].filter(x=>x.entries.length);
  }

  function collectPresetTargets(ids, excludedByBundle, mode) {
    const targets = new Set();
    if (!['vpn','zapret','direct'].includes(mode)) return [];
    for (const id of new Set(ids || [])) {
      if (!Object.hasOwn(bundles,id)) continue;
      const b=bundles[id], excluded=excludedByBundle?.get(id)||new Set();
      for (const raw of [...b.domains,...(mode==='zapret'?[]:b.apps||[])]) {
        const key=normalizeDomain(raw);
        if (!excluded.has(key)) targets.add(key);
      }
    }
    return [...targets];
  }


  const searchNames = {
    rutracker:['рутрекер','рутреккер','ру трекер','ru tracker'],
    applemusic:['эпл музыка','эппл музыка','эпл мьюзик','apple musik'],
    youtubemusic:['ютуб музыка','ютуб мьюзик','youtube music','yt music'],
    youtube:['ютуб','ютьюб','you tube'],
    yandexmusic:['яндекс музыка','yandex music','яндексмузыка'],
    vkmusic:['вк музыка','вконтакте музыка','vk music','boom'],
    zvuk:['звук','сберзвук','sberzvuk'], kionmusic:['мтс музыка','мтс music','mts music','кион','kion music'],
    deezer:['дизер'], tidal:['тайдал','тидал'], bandcamp:['бэндкэмп','бендкемп','бэндкамп'],
    qobuz:['кобуз','кьюбуз'], amazonmusic:['амазон музыка','amazon music'], lastfm:['ласт фм','ластфм'],
    mixcloud:['миксклауд','микс клауд'], spotify:['спотифай','спотифи'], soundcloud:['саундклауд','саунд клауд'],
    telegram:['телеграм','телеграмм','тг'], discord:['дискорд'], chatgpt:['чат гпт','чатгпт','чат жпт'],
    internetarchive:['архив интернета','вейбэк','wayback machine'], wikipedia:['википедия','вики'],
    rutube:['рутуб','ру туб'], kinopoisk:['кинопоиск','kino poisk'], ivi:['иви'],
    vimeo:['вимео'], kick:['кик'], modrinth:['модринт','модринс'], curseforge:['курсфордж','курс фордж'],
    nexusmods:['нексус модс','нексус'], openstreetmap:['осм','карты osm'], stackoverflow:['стек оверфлоу','стэковерфлоу']
  };
  function normalizeSearchText(raw) {
    return String(raw||'').toLowerCase().normalize('NFKD').replace(/\p{M}+/gu,'')
      .replace(/[^\p{L}\p{N}]+/gu,' ').trim();
  }
  function searchNeedle(raw) {
    const text=String(raw||'').trim();
    if(/^(?:https?:\/\/|[\w.-]+\.[a-z]{2,}[/:?#])/i.test(text)){
      try{return new URL(/^https?:\/\//i.test(text)?text:'https://'+text).hostname.replace(/^www\./i,'');}catch{}
    }
    return text.replace(/^www\./i,'');
  }
  function searchBundles(raw, category='all') {
    const needle=normalizeSearchText(searchNeedle(raw)), terms=needle.split(' ').filter(Boolean);
    const matches=[];
    for(const [id,b] of Object.entries(bundles)){
      if(category!=='all'&&b.category!==category)continue;
      const names=[b.title,id,...(searchNames[id]||[]),...(b.names||[])].map(normalizeSearchText);
      const domains=[...b.domains,...(b.apps||[])];
      const label=normalizeSearchText(groups[b.category]?.title);
      const data=names.concat(domains.map(normalizeSearchText),label).join(' ');
      if(terms.length&&!terms.every(t=>data.includes(t)))continue;
      const matchedDomain=terms.length?domains.find(d=>terms.every(t=>normalizeSearchText(d).includes(t))):null;
      const exactHost=matchedDomain&&normalizeSearchText(matchedDomain)===needle;
      const score=!terms.length?0:names.includes(needle)?6:exactHost?5:
        names.some(n=>n.startsWith(needle))?4:matchedDomain?3:names.some(n=>n.includes(needle))?2:1;
      matches.push({id,matchedDomain,score});
    }
    if(terms.length)matches.sort((a,b)=>b.score-a.score);
    else if(Object.hasOwn(groups,category)){
      const order=new Map(groups[category].bundles.map((id,i)=>[id,i]));
      matches.sort((a,b)=>(order.get(a.id)??1000)-(order.get(b.id)??1000));
    }
    return matches;
  }


  const icons = {
    grip: '<circle cx="9" cy="5" r="1"/><circle cx="15" cy="5" r="1"/><circle cx="9" cy="12" r="1"/><circle cx="15" cy="12" r="1"/><circle cx="9" cy="19" r="1"/><circle cx="15" cy="19" r="1"/>',

    edit: '<path d="M5 19l1-4L15.5 5.5a2.12 2.12 0 0 1 3 3L9 18l-4 1Z"/><path d="M13.5 7.5l3 3"/>',
    routeUp: '<path d="M12 19V5m-5 5 5-5 5 5"/>',
    routeSort: '<path d="m8 9 4-4 4 4m-8 6 4 4 4-4"/>',
    routeDown: '<path d="M12 5v14m-5-5 5 5 5-5"/>',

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
    close: '<path d="M5.5 5.5l13 13m0-13-13 13"/>',
    info: '<circle cx="12" cy="12" r="9"/><path d="M12 11v5m0-8h.01"/>',
  };

  function normalizeDomain(value) {
    const raw = String(value || '').trim().toLowerCase();
    const path = raw.replace(/^"(.+\.exe)"$/, '$1');
    if (path.endsWith('.exe') && !path.includes('://')) return path.split(/[\\/]/).pop();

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
    return String(value || '').trim().toLowerCase().replace(/^"(.+\.exe)"$/, '$1').endsWith('.exe');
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
    return `<svg class="${className}" viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${icons[name] || icons.globe}</svg>`;
  }

  return Object.freeze({ bundles, groups, bundleSections, bundleLinks, collectPresetTargets, searchBundles, brandLogoIDs, review, trustedSources, collectDomains, collectTargets, classifyTarget, mergeEntries, moveDomains, placeEntry, parseBuckets, serializeBuckets, findConflicts, normalizeDomain, isProcess, icon });

})();
window.ZMRoutePresets = ZMRoutePresets;
