<script setup lang="ts">
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { Events } from '@wailsio/runtime'
import { AppService } from '../bindings/livebuddy'

interface ProxySettings {
  mode: string
  enabled: boolean
  url: string
  username: string
  password: string
}

interface Settings {
  themeVersion: number
  apiKey: string
  targetLanguageCode: string
  userPrompt: string
  audioSource: string
  echoTargetLanguage: boolean
  audioPlayerVolume: number
  audioPlayerMuted: boolean
  backgroundOpacity: number
  subtitleFontSize: number
  subtitleFontFamily: string
  subtitleBold: boolean
  subtitleItalic: boolean
  subtitleUnderline: boolean
  subtitleColour: string
  proxy: ProxySettings
}

interface LogEntry { time: string; level: string; message: string }
interface TranscriptLine { text: string; languageCode?: string; timestamp: string }
interface TranscriptSession { id: string; startedAt: string; endedAt?: string; targetLanguage: string; audioSource: string; lines: TranscriptLine[] }
interface Snapshot {
  running: boolean
  status: string
  statusLevel: string
  caption: string
  audioLevel: number
  logs: LogEntry[]
}

const view = new URLSearchParams(location.search).get('view') || 'settings'
const isHUD = view === 'hud'
const activeTab = ref('general')
const saving = ref(false)
const testing = ref(false)
const notice = ref('')
const errorMessage = ref('')
const transcripts = ref<TranscriptSession[]>([])
const captionScroller = ref<HTMLElement | null>(null)

const settings = reactive<Settings>({
  themeVersion: 1, apiKey: '', targetLanguageCode: 'zh', userPrompt: '', audioSource: 'screen',
  echoTargetLanguage: true, audioPlayerVolume: 1, audioPlayerMuted: false,
  backgroundOpacity: .88, subtitleFontSize: 30, subtitleFontFamily: 'Segoe UI',
  subtitleBold: true, subtitleItalic: false, subtitleUnderline: false,
  subtitleColour: '#111827', proxy: { mode: 'system', enabled: false, url: 'http://127.0.0.1:7890', username: '', password: '' },
})
const snapshot = reactive<Snapshot>({ running: false, status: '准备就绪', statusLevel: 'stopped', caption: '', audioLevel: 0, logs: [] })

const languages = [
  ['zh', '中文'], ['en', '英语'], ['ja', '日语'], ['ko', '韩语'],
  ['fr', '法语'], ['de', '德语'], ['es', '西班牙语'], ['ru', '俄语'],
  ['vi', '越南语'], ['pt', '葡萄牙语'], ['it', '意大利语'], ['th', '泰语'],
]

const hudStyle = computed(() => ({
  '--hud-opacity': String(settings.backgroundOpacity),
  '--caption-size': `${settings.subtitleFontSize}px`,
  '--caption-colour': settings.subtitleColour,
  '--caption-font': settings.subtitleFontFamily,
  '--caption-weight': settings.subtitleBold ? '700' : '400',
  '--caption-style': settings.subtitleItalic ? 'italic' : 'normal',
  '--caption-decoration': settings.subtitleUnderline ? 'underline' : 'none',
}))

function assignSettings(value: Settings) {
  Object.assign(settings, value)
  settings.proxy = Object.assign(settings.proxy, value.proxy || {})
}

function assignSnapshot(value: Snapshot) {
  const justStopped = snapshot.running && !value.running
  Object.assign(snapshot, value)
  snapshot.logs = value.logs || []
  if (justStopped) void loadTranscripts()
}

async function loadTranscripts() { transcripts.value = await AppService.GetTranscripts() as unknown as TranscriptSession[] }
async function deleteTranscript(id: string) { await AppService.DeleteTranscript(id); await loadTranscripts() }
async function clearTranscripts() { await AppService.ClearTranscripts(); await loadTranscripts() }
function selectTab(tab: string) { activeTab.value = tab; if (tab === 'history') void loadTranscripts() }
function transcriptText(session: TranscriptSession) { return (session.lines || []).map(line => line.text).join(' ') }

async function scrollCaptionToBottom() {
  await nextTick()
  const scroller = captionScroller.value
  if (scroller) scroller.scrollTop = scroller.scrollHeight
}

watch(() => [snapshot.caption, settings.subtitleFontSize], scrollCaptionToBottom, { flush: 'post' })

async function toggle() {
  errorMessage.value = ''
  try { await AppService.Toggle() } catch (error) { errorMessage.value = String(error) }
}

async function save() {
  saving.value = true; notice.value = ''; errorMessage.value = ''
  try {
    await AppService.SaveSettings(settings as any)
    notice.value = '设置已保存'
    setTimeout(() => notice.value = '', 2500)
  } catch (error) { errorMessage.value = String(error) }
  finally { saving.value = false }
}

async function testConnection() {
  testing.value = true; notice.value = ''; errorMessage.value = ''
  try {
    const result = await AppService.TestConnection(settings as any)
    if (result.ok) notice.value = result.message
    else errorMessage.value = result.message
  } catch (error) { errorMessage.value = String(error) }
  finally { testing.value = false }
}

function formatTime(value: string) {
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? '' : date.toLocaleTimeString()
}

onMounted(async () => {
  assignSettings(await AppService.GetSettings() as unknown as Settings)
  assignSnapshot(await AppService.GetSnapshot() as unknown as Snapshot)
  await loadTranscripts()
  Events.On('app:state', event => assignSnapshot(event.data as Snapshot))
  Events.On('app:settings', event => assignSettings(event.data as Settings))
})
</script>

<template>
  <main v-if="isHUD" class="hud-shell" :style="hudStyle">
    <section class="hud-card">
      <div class="hud-drag-region">
        <div class="hud-status">
          <span class="status-dot" :class="snapshot.statusLevel"></span>
          <span>{{ snapshot.status }}</span>
          <div v-if="snapshot.running" class="meter" aria-label="Audio level">
            <i v-for="n in 8" :key="n" :style="{ height: `${5 + Math.max(0, snapshot.audioLevel * 28 - Math.abs(n - 4.5) * 3)}px` }"></i>
          </div>
        </div>
        <div class="hud-actions no-drag">
          <button class="icon-btn" :title="snapshot.running ? '停止' : '开始'" @click="toggle">{{ snapshot.running ? 'Ⅱ' : '▶' }}</button>
          <button class="icon-btn" title="设置" @click="AppService.ShowSettings()">⚙</button>
          <button class="icon-btn" title="最小化" @click="AppService.MinimiseHUD()">—</button>
          <button class="icon-btn close" title="隐藏到托盘" @click="AppService.HideHUD()">×</button>
        </div>
      </div>
      <div ref="captionScroller" class="caption-text" :class="{ placeholder: !snapshot.caption }">
        <div class="caption-content">{{ snapshot.caption || '实时字幕将在这里显示…' }}</div>
      </div>
      <div v-if="errorMessage" class="hud-error">{{ errorMessage }}</div>
    </section>
  </main>

  <main v-else class="settings-shell">
    <aside class="sidebar">
      <div class="brand"><span class="brand-icon">译</span><div><strong>LiveBuddy</strong><small>Windows 实时翻译</small></div></div>
      <nav>
        <button :class="{ active: activeTab === 'general' }" @click="selectTab('general')">翻译设置</button>
        <button :class="{ active: activeTab === 'network' }" @click="selectTab('network')">网络代理</button>
        <button :class="{ active: activeTab === 'appearance' }" @click="selectTab('appearance')">HUD 外观</button>
        <button :class="{ active: activeTab === 'history' }" @click="selectTab('history')">转录历史</button>
        <button :class="{ active: activeTab === 'logs' }" @click="selectTab('logs')">运行日志</button>
      </nav>
      <div class="sidebar-status">
        <span class="status-dot" :class="snapshot.statusLevel"></span>
        <div><strong>{{ snapshot.status }}</strong><small>{{ snapshot.running ? '翻译正在运行' : '程序驻留在通知区域' }}</small></div>
      </div>
    </aside>

    <section class="settings-content">
      <header class="settings-header">
        <div><h1>{{ activeTab === 'general' ? '翻译设置' : activeTab === 'network' ? '网络代理' : activeTab === 'appearance' ? 'HUD 外观' : activeTab === 'history' ? '转录历史' : '运行日志' }}</h1><p>配置 Windows 实时翻译客户端。</p></div>
        <div class="header-actions">
          <button class="secondary" @click="AppService.ShowHUD()">显示 HUD</button>
          <button class="primary" @click="toggle">{{ snapshot.running ? '停止翻译' : '开始翻译' }}</button>
        </div>
      </header>

      <div v-if="errorMessage" class="alert error">{{ errorMessage }}</div>
      <div v-if="notice" class="alert success">{{ notice }}</div>

      <div v-if="activeTab === 'general'" class="panel-stack">
        <section class="panel">
          <h2>Gemini</h2>
          <label>API Key<input v-model="settings.apiKey" type="password" autocomplete="off" placeholder="Google AI Studio API Key"></label>
          <label>系统提示词<textarea v-model="settings.userPrompt" rows="4"></textarea></label>
        </section>
        <section class="panel grid-two">
          <label>音频来源<select v-model="settings.audioSource"><option value="screen">系统音频</option><option value="microphone">麦克风</option><option value="both">系统音频 + 麦克风</option></select></label>
          <label>目标语言<select v-model="settings.targetLanguageCode"><option v-for="language in languages" :key="language[0]" :value="language[0]">{{ language[1] }} ({{ language[0] }})</option></select></label>
          <label class="switch-row"><span><strong>播放译文语音</strong><small>播放 Gemini 返回的 24kHz 译文音频</small></span><input v-model="settings.echoTargetLanguage" type="checkbox"></label>
          <label>播放音量<div class="range-row"><input v-model.number="settings.audioPlayerVolume" type="range" min="0" max="1" step="0.01"><span>{{ Math.round(settings.audioPlayerVolume * 100) }}%</span></div></label>
        </section>
      </div>

      <div v-else-if="activeTab === 'network'" class="panel-stack">
        <section class="panel">
          <label>代理模式<select v-model="settings.proxy.mode"><option value="system">跟随 Windows 系统代理（默认）</option><option value="direct">直连，不使用代理</option><option value="manual">手动 HTTP 代理</option></select></label>
          <div class="grid-two" :class="{ disabled: settings.proxy.mode !== 'manual' }">
            <label class="span-two">代理地址<input v-model="settings.proxy.url" :disabled="settings.proxy.mode !== 'manual'" placeholder="http://127.0.0.1:7890"></label>
            <label>用户名<input v-model="settings.proxy.username" :disabled="settings.proxy.mode !== 'manual'" autocomplete="off"></label>
            <label>密码<input v-model="settings.proxy.password" :disabled="settings.proxy.mode !== 'manual'" type="password" autocomplete="off"></label>
          </div>
          <p class="hint">WSS 通过 HTTP CONNECT 隧道连接。代理密码保存在 Windows 凭据管理器中。</p>
          <button class="secondary" :disabled="testing" @click="testConnection">{{ testing ? '正在测试…' : '测试连接' }}</button>
        </section>
      </div>

      <div v-else-if="activeTab === 'appearance'" class="panel-stack">
        <section class="panel grid-two">
          <label>背景不透明度<div class="range-row"><input v-model.number="settings.backgroundOpacity" type="range" min="0.15" max="0.95" step="0.01"><span>{{ Math.round(settings.backgroundOpacity * 100) }}%</span></div></label>
          <label>字号<div class="range-row"><input v-model.number="settings.subtitleFontSize" type="range" min="10" max="60" step="1"><span>{{ settings.subtitleFontSize }}px</span></div></label>
          <label>字体<select v-model="settings.subtitleFontFamily"><option>Segoe UI</option><option>Arial</option><option>Georgia</option><option>Consolas</option><option>Microsoft YaHei</option></select></label>
          <label>文字颜色<input v-model="settings.subtitleColour" type="color"></label>
          <div class="style-buttons span-two"><label><input v-model="settings.subtitleBold" type="checkbox"> 粗体</label><label><input v-model="settings.subtitleItalic" type="checkbox"> 斜体</label><label><input v-model="settings.subtitleUnderline" type="checkbox"> 下划线</label></div>
        </section>
        <section class="hud-preview" :style="hudStyle"><span>实时翻译字幕预览</span></section>
      </div>

      <section v-else-if="activeTab === 'history'" class="panel-stack history-stack">
        <div class="history-toolbar"><span>已保存 {{ transcripts.length }} 个会话</span><button class="secondary small" :disabled="!transcripts.length" @click="clearTranscripts">全部清除</button></div>
        <article v-for="session in transcripts" :key="session.id" class="transcript-card">
          <div class="transcript-meta"><div><strong>{{ new Date(session.startedAt).toLocaleString() }}</strong><small>{{ session.audioSource }} → {{ session.targetLanguage }} · {{ session.lines?.length || 0 }} 行</small></div><button class="danger-link" @click="deleteTranscript(session.id)">删除</button></div>
          <p>{{ transcriptText(session) || '本次会话没有捕获到译文。' }}</p>
        </article>
        <p v-if="!transcripts.length" class="empty-history">开始翻译后，转录历史会显示在这里。</p>
      </section>

      <section v-else class="panel logs-panel">
        <div class="panel-title"><h2>最近活动</h2><button class="secondary small" @click="AppService.ClearLogs()">清除</button></div>
        <div class="logs"><div v-for="(entry, index) in snapshot.logs" :key="index" class="log-row" :class="entry.level"><time>{{ formatTime(entry.time) }}</time><span>{{ entry.message }}</span></div><p v-if="!snapshot.logs.length" class="empty">暂无日志。</p></div>
      </section>

      <footer v-if="activeTab !== 'logs' && activeTab !== 'history'" class="save-bar"><span>关闭窗口后，LiveBuddy 会继续在右下角通知区域运行。</span><button class="primary" :disabled="saving" @click="save">{{ saving ? '正在保存…' : '保存设置' }}</button></footer>
    </section>
  </main>
</template>
