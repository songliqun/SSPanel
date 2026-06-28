<template>
  <div class="nodes">
    <el-card>
      <template #header>
        <div style="display: flex; justify-content: space-between; align-items: center">
          <span>节点管理</span>
          <el-button type="primary" @click="showAddDialog">添加节点</el-button>
        </div>
      </template>

      <el-table :data="nodes" style="width: 100%">
        <el-table-column prop="id" label="ID" width="60" />
        <el-table-column prop="name" label="名称" width="120" />
        <el-table-column prop="protocol" label="协议" width="90">
          <template #default="{ row }">
            <el-tag>{{ row.protocol.toUpperCase() }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="address" label="地址" width="150" />
        <el-table-column prop="port" label="端口" width="80" />
        <el-table-column prop="transport" label="传输" width="80" />
        <el-table-column label="TLS" width="70">
          <template #default="{ row }">
            <el-tag :type="row.tls || row.streamSecurity ? 'success' : 'info'" size="small">
              {{ row.streamSecurity || (row.tls ? 'TLS' : '无') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="enable" label="状态" width="70">
          <template #default="{ row }">
            <el-switch v-model="row.enable" @change="toggleNode(row)" />
          </template>
        </el-table-column>
        <el-table-column prop="remark" label="备注" width="150" />
        <el-table-column label="操作" width="150">
          <template #default="{ row }">
            <el-button size="small" @click="showEditDialog(row)">编辑</el-button>
            <el-button size="small" type="danger" @click="deleteNode(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog v-model="dialogVisible" :title="isEdit ? '编辑节点' : '添加节点'" width="750px" top="5vh">
      <el-form ref="formRef" :model="form" :rules="rules" label-width="120px">
        <!-- 基本信息 -->
        <el-collapse>
          <el-collapse-item title="基本信息" name="1">
            <el-form-item label="节点名称" prop="name">
              <el-input v-model="form.name" placeholder="节点显示名称" />
            </el-form-item>
            <el-form-item label="服务器" prop="serverId">
              <el-select v-model="form.serverId" placeholder="选择服务器" style="width: 100%">
                <el-option v-for="s in serverList" :key="s.id" :label="s.name" :value="s.id" />
              </el-select>
            </el-form-item>
             <el-form-item label="协议" prop="protocol">
              <el-select v-model="form.protocol" style="width: 100%">
                <el-option label="VMess" value="vmess" />
                <el-option label="VLESS" value="vless" />
                <el-option label="Trojan" value="trojan" />
                <el-option label="Shadowsocks" value="shadowsocks" />
              </el-select>
            </el-form-item>
            <el-form-item label="地址" prop="address">
              <el-input v-model="form.address" placeholder="默认使用服务器地址" />
            </el-form-item>
            <el-form-item label="端口" prop="port">
              <el-input-number v-model="form.port" :min="1" :max="65535" style="width: 100%" />
            </el-form-item>
            <el-form-item label="绑定地址">
              <el-input v-model="form.listen" placeholder="留空则监听所有地址 (0.0.0.0)" />
            </el-form-item>
            <el-form-item label="备注">
              <el-input v-model="form.remark" type="textarea" :rows="2" placeholder="节点备注信息" />
            </el-form-item>
            <el-form-item label="前置节点">
              <div style="display: flex; gap: 12px; width: 100%; flex-wrap: wrap">
                <el-radio-group v-model="form.parentNodeType" style="flex-shrink: 0">
                  <el-radio value="">无</el-radio>
                  <el-radio value="node">其他节点</el-radio>
                  <el-radio value="group" v-if="hasMiddleNodeGroup">中间节点</el-radio>
                </el-radio-group>
                <el-select v-model="form.parentId" placeholder="选择前置节点" style="flex: 1; min-width: 200px" :disabled="form.parentNodeType !== 'node'">
                  <el-option label="无" :value="0" />
                  <el-option v-for="n in availableParentNodes" :key="n.id" :label="n.name" :value="n.id" />
                </el-select>
              </div>
            </el-form-item>
          </el-collapse-item>

          <!-- 传输层设置 -->
          <el-collapse-item :title="'传输层设置 (' + (form.transport || 'tcp').toUpperCase() + ')'" name="2">
            <el-form-item label="传输方式" prop="transport">
              <el-select v-model="form.transport" style="width: 100%">
                <el-option label="TCP" value="tcp" />
                <el-option label="WebSocket" value="ws" />
                <el-option label="HTTP/2" value="h2" />
                <el-option label="gRPC" value="grpc" />
                <el-option label="QUIC" value="quic" />
                <el-option label="HTTPUpgrade" value="httpupgrade" />
                <el-option label="SplitHTTP" value="splithttp" />
                <el-option label="XHTTP" value="xhttp" />
              </el-select>
            </el-form-item>

            <!-- TCP 设置 -->
            <template v-if="form.transport === 'tcp'">
              <el-form-item label="Header 类型">
                <el-select v-model="form.headerType" placeholder="默认 none" style="width: 100%">
                  <el-option label="None" value="" />
                  <el-option label="HTTP" value="http" />
                </el-select>
              </el-form-item>
              <el-form-item label="Host" v-if="form.headerType === 'http'">
                <el-input v-model="form.host" placeholder="HTTP 伪装的 Host" />
              </el-form-item>
            </template>

            <!-- WebSocket 设置 -->
            <template v-if="form.transport === 'ws'">
              <el-form-item label="WS 路径">
                <el-input v-model="form.path" placeholder="/ws" />
              </el-form-item>
              <el-form-item label="Host">
                <el-input v-model="form.host" placeholder="WebSocket Host header" />
              </el-form-item>
            </template>

            <!-- HTTP/2 设置 -->
            <template v-if="form.transport === 'h2'">
              <el-form-item label="H2 Host">
                <el-input v-model="form.host" placeholder="HTTP/2 Host" />
              </el-form-item>
              <el-form-item label="H2 路径">
                <el-input v-model="form.path" placeholder="/h2-path" />
              </el-form-item>
            </template>

            <!-- gRPC 设置 -->
            <template v-if="form.transport === 'grpc'">
              <el-form-item label="Service Name">
                <el-input v-model="form.serviceName" placeholder="gRPC 服务名称" />
              </el-form-item>
              <el-form-item label="Multi Mode">
                <el-switch v-model="form.grpcMultiMode" />
              </el-form-item>
              <el-form-item label="Idle Timeout (秒)">
                <el-input-number v-model="form.grpcIdleTimeout" :min="0" :max="3600" />
              </el-form-item>
              <el-form-item label="Health Check">
                <el-switch v-model="form.grpcHealthCheck" />
              </el-form-item>
              <el-form-item label="Permit Without Stream">
                <el-switch v-model="form.grpcPermitWithoutStream" />
              </el-form-item>
            </template>

            <!-- QUIC 设置 -->
            <template v-if="form.transport === 'quic'">
              <el-form-item label="QUIC 加密">
                <el-select v-model="form.quicSecurity" style="width: 100%">
                  <el-option label="None" value="none" />
                  <el-option label="AES-128-GCM" value="aes-128-gcm" />
                  <el-option label="ChaCha20-Poly1305" value="chacha20-poly1305" />
                </el-select>
              </el-form-item>
              <el-form-item label="QUIC 密钥">
                <el-input v-model="form.quicKey" placeholder="QUIC 加密密钥" />
              </el-form-item>
              <el-form-item label="QUIC Header">
                <el-select v-model="form.quicType" style="width: 100%">
                  <el-option label="SRTP" value="srtp" />
                  <el-option label="uTP" value="utp" />
                  <el-option label="微信视频" value="wechat-video" />
                  <el-option label="DTLS 1.2" value="dtls" />
                  <el-option label="WireGuard" value="wireguard" />
                </el-select>
              </el-form-item>
            </template>

            <!-- HTTPUpgrade 设置 -->
            <template v-if="form.transport === 'httpupgrade'">
              <el-form-item label="Host">
                <el-input v-model="form.httpUpHost" placeholder="Host header" />
              </el-form-item>
              <el-form-item label="路径">
                <el-input v-model="form.httpUpPath" placeholder="/path" />
              </el-form-item>
            </template>

            <!-- SplitHTTP 设置 -->
            <template v-if="form.transport === 'splithttp'">
              <el-form-item label="Host">
                <el-input v-model="form.host" placeholder="Host header" />
              </el-form-item>
              <el-form-item label="路径">
                <el-input v-model="form.path" placeholder="/path" />
              </el-form-item>
            </template>

            <!-- XHTTP 设置 -->
            <template v-if="form.transport === 'xhttp'">
              <el-form-item label="Host">
                <el-input v-model="form.host" placeholder="Host header" />
              </el-form-item>
              <el-form-item label="路径">
                <el-input v-model="form.path" placeholder="/path" />
              </el-form-item>
              <el-form-item label="模式">
                <el-select v-model="form.xhttpMode" style="width: 100%">
                  <el-option label="Stream" value="stream" />
                  <el-option label="Stream-Up" value="stream-up" />
                  <el-option label="Stream-Down" value="stream-down" />
                  <el-option label="Stream-One-Way" value="stream-one-way" />
                </el-select>
              </el-form-item>
              <el-form-item label="PR Name">
                <el-input v-model="form.xhttpPrName" placeholder="PR Name" />
              </el-form-item>
            </template>
          </el-collapse-item>

          <!-- TLS/加密设置 -->
          <el-collapse-item :title="'TLS / 加密设置 (' + (form.streamSecurity || (form.tls ? 'tls' : 'none')) + ')'" name="3">
            <el-form-item label="流加密类型">
              <el-select v-model="form.streamSecurity" style="width: 100%">
                <el-option label="无" value="none" />
                <el-option label="TLS" value="tls" v-if="form.protocol !== 'shadowsocks'" />
                <el-option label="REALITY" value="reality" v-if="form.protocol === 'vless' || form.protocol === 'trojan'" />
              </el-select>
            </el-form-item>

            <!-- TLS 设置 -->
            <template v-if="form.streamSecurity === 'tls'">
              <el-form-item label="SNI">
                <el-input v-model="form.sni" placeholder="Server Name Indication" />
              </el-form-item>
              <el-form-item label="Fingerprint">
                <el-select v-model="form.fingerprint" placeholder="默认 chrome" style="width: 100%">
                  <el-option label="Chrome" value="chrome" />
                  <el-option label="Firefox" value="firefox" />
                  <el-option label="Safari" value="safari" />
                  <el-option label="iOS" value="ios" />
                  <el-option label="Android" value="android" />
                  <el-option label="Edge" value="edge" />
                  <el-option label="QQ" value="qq" />
                </el-select>
              </el-form-item>
              <el-form-item label="ALPN">
                <el-select v-model="form.alpn" multiple style="width: 100%">
                  <el-option label="h2" value="h2" />
                  <el-option label="http/1.1" value="http/1.1" />
                </el-select>
              </el-form-item>
              <el-form-item label="Allow Insecure">
                <el-switch v-model="form.allowInsecure" />
              </el-form-item>
            </template>

            <!-- REALITY 设置 -->
            <template v-if="form.streamSecurity === 'reality'">
              <el-form-item label="Server Names">
                <el-input v-model="form.realityServerNames" placeholder="逗号分隔的服务名 (如 www.cloudflare.com,www.example.com)" />
              </el-form-item>
              <el-form-item label="Dest">
                <el-input v-model="form.realityDest" placeholder="目标地址:端口 (如 google.com:443)" />
              </el-form-item>
              <el-form-item label="Xver">
                <el-input-number v-model="form.realityXver" :min="0" :max="3" />
              </el-form-item>
              <el-form-item label="Short ID">
                <el-input v-model="form.realityShortId" placeholder="点击右侧按钮随机生成">
                  <template #append>
                    <el-button @click="randomizeShortId">随机生成</el-button>
                  </template>
                </el-input>
              </el-form-item>
              <el-form-item label="SpiderX">
                <el-input v-model="form.realitySpiderX" placeholder="SpiderX 路径 (如 /)" />
              </el-form-item>
              <el-form-item label="密钥对">
                <div style="display: flex; gap: 8px; width: 100%">
                  <el-input v-model="form.realityPrivateKey" placeholder="Private Key (点击「随机生成」自动创建)" style="flex: 1">
                    <template #append>
                      <el-button @click="generateRealityKeys">随机生成</el-button>
                    </template>
                  </el-input>
                  <el-input v-model="form.realityPublicKey" placeholder="Public Key (自动生成)" style="flex: 1; background-color: #f5f7fa" readonly />
                </div>
              </el-form-item>
            </template>
          </el-collapse-item>

          <!-- Sniffing 设置 -->
          <el-collapse-item title="Sniffing 设置" name="5">
            <el-form-item label="Enabled">
              <el-switch v-model="form.sniffingEnabled" />
            </el-form-item>
            <el-form-item label="Route Only">
              <el-switch v-model="form.sniffingRouteOnly" />
            </el-form-item>
            <el-form-item label="Dest Override">
              <el-select v-model="form.sniffingDestOverride" multiple style="width: 100%">
                <el-option label="http" value="http" />
                <el-option label="tls" value="tls" />
                <el-option label="quic" value="quic" />
                <el-option label="fakedns" value="fakedns" />
                <el-option label="dns" value="dns" />
              </el-select>
            </el-form-item>
          </el-collapse-item>

          <!-- 协议特定参数 -->
          <el-collapse-item :title="'协议特定参数 (' + form.protocol.toUpperCase() + ')'" name="4">
            <el-form-item label="User Level">
              <el-input-number v-model="form.userLevel" :min="0" :max="255" />
            </el-form-item>

            <!-- VLESS 特定 -->
            <template v-if="form.protocol === 'vless'">
              <el-form-item label="Flow">
                <el-select v-model="form.flow" placeholder="选择 Flow (留空则不启用)" clearable style="width: 100%">
                  <el-option label="xtls-rprx-vision" value="xtls-rprx-vision" />
                  <el-option label="none" value="" />
                </el-select>
              </el-form-item>
            </template>

            <!-- Trojan 特定 -->
            <template v-if="form.protocol === 'trojan'">
              <el-form-item label="Flow">
                <el-select v-model="form.flow" placeholder="选择 Flow (留空则不启用)" clearable style="width: 100%">
                  <el-option label="xtls-rprx-vision" value="xtls-rprx-vision" />
                  <el-option label="none" value="" />
                </el-select>
              </el-form-item>
              <el-form-item label="Flood (Padding)">
                <el-switch v-model="form.trojanFlood" />
              </el-form-item>
            </template>

            <!-- Shadowsocks 特定 -->
            <template v-if="form.protocol === 'shadowsocks'">
              <el-form-item label="加密方式">
                <el-select v-model="form.method" style="width: 100%">
                  <el-option label="AES-256-GCM" value="aes-256-gcm" />
                  <el-option label="AES-128-GCM" value="aes-128-gcm" />
                  <el-option label="ChaCha20-Poly1305" value="chacha20-ietf-poly1305" />
                  <el-option label="ChaCha20-IETF" value="chacha20-ietf" />
                  <el-option label="2022-Blake3-AES-128-GCM" value="2022-blake3-aes-128-gcm" />
                  <el-option label="2022-Blake3-AES-256-GCM" value="2022-blake3-aes-256-gcm" />
                  <el-option label="2022-Blake3-Chacha20-Poly1305" value="2022-blake3-chacha20-poly1305" />
                </el-select>
              </el-form-item>
            </template>

            <!-- VMess 特定 -->
            <template v-if="form.protocol === 'vmess'">
              <el-form-item label="Alter ID">
                <el-input-number v-model="form.alterId" :min="0" :max="65535" />
              </el-form-item>
            </template>
          </el-collapse-item>
        </el-collapse>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" @click="submitForm" :loading="submitting">确定</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, onMounted, watch, computed } from 'vue'
import { nodeAPI, serverAPI } from '@/api'
import request from '@/api/request'
import { ElMessage, ElMessageBox } from 'element-plus'
import type { FormInstance, FormRules } from 'element-plus'

const nodes = ref<any[]>([])
const serverList = ref<any[]>([])
const nodeList = ref<any[]>([]) // 用于前置节点选择
const hasMiddleNodeGroup = ref(false) // 模板中是否有中间节点组

// 可用的前置节点列表（排除自己）
const availableParentNodes = computed(() => {
  return nodeList.value.filter((n: any) => n.id !== editingId.value)
})

const dialogVisible = ref(false)
const isEdit = ref(false)
const editingId = ref(0)
const submitting = ref(false)

const form = reactive({
  // 基本信息
  name: '',
  serverId: undefined as number | undefined,
  protocol: 'vmess',
  address: '',
  port: 10086,
  listen: '',
  remark: '',
  enable: true,
  // 传输层
  alterId: 0,
  transport: 'tcp',
  path: '',
  host: '',
  serviceName: '',
  headerType: '',
  grpcMultiMode: false,
  grpcIdleTimeout: 0,
  grpcHealthCheck: false,
  grpcPermitWithoutStream: false,
  quicSecurity: 'none',
  quicKey: '',
  quicType: 'srtp',
  httpUpHost: '',
  httpUpPath: '',
  xhttpMode: 'stream',
  xhttpPrName: '',
  // TLS/REALITY
  tls: false,
  sni: '',
  streamSecurity: 'none',
  fingerprint: 'chrome',
  alpn: ['h2', 'http/1.1'] as string[],
  allowInsecure: false,
  realityDest: '',
  realityXver: 0,
  realityShortId: '',
  realitySpiderX: '',
  realityPrivateKey: '',
  realityPublicKey: '',
  realityServerNames: '',
  // Sniffing
  sniffingEnabled: true,
  sniffingDestOverride: ['http', 'tls', 'quic'] as string[],
  sniffingRouteOnly: true,
  // 协议特定
  method: 'aes-256-gcm',
  userLevel: 0,
  trojanFlood: false,
  flow: '',
  // 前置节点（链式代理）
  parentNodeType: '', // '': 无, 'node': 其他节点, 'group': 中间节点组
  parentId: 0,
})

const rules = reactive<FormRules>({
  name: [{ required: true, message: '请输入节点名称', trigger: 'blur' }],
  serverId: [{ required: true, message: '请选择服务器', trigger: 'change' }],
  protocol: [{ required: true, message: '请选择协议', trigger: 'change' }],
  port: [{ required: true, message: '请输入端口', trigger: 'blur' }],
})

const formRef = ref<FormInstance>()

// 保持 tls (boolean) 和 streamSecurity (string) 同步
// streamSecurity 是表单中唯一的来源字段（下拉框绑定的字段）
// tls 是根据 streamSecurity 派生的冗余字段（向后兼容旧数据）
watch(
  () => form.streamSecurity,
  (val) => {
    form.tls = val === 'tls'
  }
)

// 协议切换时，自动修正不兼容的字段
// VMess: 不支持 REALITY → 降级为 TLS; 不支持 Flow
// Shadowsocks: 不需要 TLS/REALITY → 降级为 none; 不支持 Flow
// VLESS/Trojan: 支持 TLS + REALITY + Flow
watch(
  () => form.protocol,
  (proto) => {
    if (proto === 'vmess' && form.streamSecurity === 'reality') {
      form.streamSecurity = 'tls'
    } else if (proto === 'shadowsocks') {
      form.streamSecurity = 'none'
    }
    // VMess 和 Shadowsocks 不支持 Flow
    if (proto === 'vmess' || proto === 'shadowsocks') {
      form.flow = ''
    }
    // Shadowsocks 不需要 SNI/Fingerprint/ALPN
    if (proto === 'shadowsocks') {
      form.sni = ''
    }
  }
)

onMounted(async () => {
  await Promise.all([loadNodes(), loadServers(), loadNodesForParent(), checkMiddleNodeGroup()])
})

async function loadNodesForParent() {
  try {
    nodeList.value = await nodeAPI.list()
  } catch (error) {
    console.error(error)
  }
}

async function checkMiddleNodeGroup() {
  try {
    const res: any = await request.get('/subscription/template-check')
    hasMiddleNodeGroup.value = !!res.hasMiddleNodeGroup
  } catch {
    hasMiddleNodeGroup.value = false
  }
}

async function loadNodes() {
  try {
    nodes.value = await nodeAPI.list()
  } catch (error) {
    console.error(error)
  }
}

async function loadServers() {
  try {
    serverList.value = await serverAPI.list()
  } catch (error) {
    console.error(error)
  }
}

function resetForm() {
  Object.assign(form, {
    name: '',
    serverId: undefined,
    protocol: 'vmess',
    address: '',
    port: 10086,
    listen: '',
    remark: '',
    enable: true,
    alterId: 0,
    transport: 'tcp',
    path: '',
    host: '',
    serviceName: '',
    headerType: '',
    grpcMultiMode: false,
    grpcIdleTimeout: 0,
    grpcHealthCheck: false,
    grpcPermitWithoutStream: false,
    quicSecurity: 'none',
    quicKey: '',
    quicType: 'srtp',
    httpUpHost: '',
    httpUpPath: '',
    xhttpMode: 'stream',
    xhttpPrName: '',
    tls: false,
    sni: '',
    streamSecurity: 'none',
    fingerprint: 'chrome',
    alpn: ['h2', 'http/1.1'],
    allowInsecure: false,
    realityDest: '',
    realityXver: 0,
    realityShortId: '',
    realitySpiderX: '',
    realityPrivateKey: '',
    realityPublicKey: '',
    realityServerNames: '',
    sniffingEnabled: true,
    sniffingDestOverride: ['http', 'tls', 'quic'],
    sniffingRouteOnly: true,
    method: 'aes-256-gcm',
    userLevel: 0,
    trojanFlood: false,
    flow: '',
    // 前置节点
    parentNodeType: '',
    parentId: 0,
  })
}

function showAddDialog() {
  isEdit.value = false
  resetForm()
  dialogVisible.value = true
}

function showEditDialog(row: any) {
  isEdit.value = true
  editingId.value = row.id

  // 解析 streamSecurity：优先使用 streamSecurity 字段，否则根据 tls 字段推断
  const sec = row.streamSecurity || (row.tls ? 'tls' : 'none')
  const isTls = sec === 'tls'

  Object.assign(form, {
    name: row.name || '',
    serverId: row.serverId,
    protocol: row.protocol || 'vmess',
    address: row.address || '',
    port: row.port || 10086,
    listen: row.listen || '',
    remark: row.remark || '',
    enable: row.enable !== undefined ? row.enable : true,
    alterId: row.alterId || 0,
    transport: row.transport || 'tcp',
    path: row.path || '',
    host: row.host || '',
    serviceName: row.serviceName || '',
    headerType: row.headerType || '',
    grpcMultiMode: !!row.grpcMultiMode,
    grpcIdleTimeout: row.grpcIdleTimeout || 0,
    grpcHealthCheck: !!row.grpcHealthCheck,
    grpcPermitWithoutStream: !!row.grpcPermitWithoutStream,
    quicSecurity: row.quicSecurity || 'none',
    quicKey: row.quicKey || '',
    quicType: row.quicType || 'srtp',
    httpUpHost: row.httpUpHost || '',
    httpUpPath: row.httpUpPath || '',
    xhttpMode: row.xhttpMode || 'stream',
    xhttpPrName: row.xhttpPrName || '',
    // TLS/REALITY — 先设置 tls，再设置 streamSecurity（watcher 会同步）
    tls: isTls,
    sni: row.sni || '',
    streamSecurity: sec,
    fingerprint: row.fingerprint || 'chrome',
    alpn: row.alpn ? (Array.isArray(row.alpn) ? row.alpn : row.alpn.split(',').map((s: string) => s.trim())) : ['h2', 'http/1.1'],
    allowInsecure: !!row.allowInsecure,
    realityDest: row.realityDest || '',
    realityXver: row.realityXver || 0,
    realityShortId: row.realityShortId || '',
    realitySpiderX: row.realitySpiderX || '',
    realityPrivateKey: row.realityPrivateKey || '',
    realityPublicKey: row.realityPublicKey || '',
    realityServerNames: row.realityServerNames || '',
    sniffingEnabled: row.sniffingEnabled !== false,
    sniffingDestOverride: row.sniffingDestOverride
      ? (Array.isArray(row.sniffingDestOverride)
          ? row.sniffingDestOverride
          : row.sniffingDestOverride.split(',').map((s: string) => s.trim()))
      : ['http', 'tls', 'quic'],
    sniffingRouteOnly: row.sniffingRouteOnly !== false,
    method: row.method || 'aes-256-gcm',
    userLevel: row.userLevel || 0,
    trojanFlood: !!row.trojanFlood,
    flow: row.flow || '',
    // 前置节点
    parentNodeType: row.parentNodeType || '',
    parentId: row.parentId || 0,
  })
  dialogVisible.value = true
}

function prepareSubmitData(): any {
  const data: any = {
    name: form.name,
    serverId: form.serverId,
    protocol: form.protocol,
    address: form.address,
    port: form.port,
    listen: form.listen,
    remark: form.remark,
    alterId: form.alterId,
    transport: form.transport,
    path: form.path,
    host: form.host,
    serviceName: form.serviceName,
    headerType: form.headerType,
    grpcMultiMode: form.grpcMultiMode,
    grpcIdleTimeout: form.grpcIdleTimeout,
    grpcHealthCheck: form.grpcHealthCheck,
    grpcPermitWithoutStream: form.grpcPermitWithoutStream,
    quicSecurity: form.quicSecurity,
    quicKey: form.quicKey,
    quicType: form.quicType,
    httpUpHost: form.httpUpHost,
    httpUpPath: form.httpUpPath,
    xhttpMode: form.xhttpMode,
    xhttpPrName: form.xhttpPrName,
    tls: form.streamSecurity === 'tls',
    sni: form.sni,
    streamSecurity: form.streamSecurity,
    fingerprint: form.fingerprint,
    alpn: Array.isArray(form.alpn) ? form.alpn.join(',') : form.alpn,
    allowInsecure: form.allowInsecure,
    realityDest: form.realityDest,
    realityXver: form.realityXver,
    realityShortId: form.realityShortId,
    realitySpiderX: form.realitySpiderX,
    realityPrivateKey: form.realityPrivateKey,
    realityPublicKey: form.realityPublicKey,
    realityServerNames: form.realityServerNames,
    sniffingEnabled: form.sniffingEnabled,
    sniffingDestOverride: Array.isArray(form.sniffingDestOverride)
      ? form.sniffingDestOverride.join(',')
      : form.sniffingDestOverride,
    sniffingRouteOnly: form.sniffingRouteOnly,
    method: form.method,
    userLevel: form.userLevel,
    trojanFlood: form.trojanFlood,
    flow: form.flow,
    // 前置节点
    parentNodeType: form.parentNodeType,
    parentId: form.parentNodeType === 'node' ? form.parentId : 0,
  }
  return data
}

async function submitForm() {
  if (!formRef.value) return
  await formRef.value.validate(async (valid: boolean) => {
    if (valid) {
      submitting.value = true
      try {
        const data = prepareSubmitData()
        console.log('[Node Submit] 提交数据:', JSON.stringify(data, null, 2))
        if (isEdit.value) {
          await nodeAPI.update(editingId.value, data)
          ElMessage.success('节点更新成功')
        } else {
          await nodeAPI.create(data)
          ElMessage.success('节点添加成功')
        }
        dialogVisible.value = false
        loadNodes()
      } catch (error: any) {
        console.error('[Node Submit] 提交失败:', error)
        const msg = error?.response?.data?.error || error?.message || '操作失败'
        ElMessage.error(`保存失败: ${msg}`)
      } finally {
        submitting.value = false
      }
    }
  })
}

function randomizeShortId() {
  const bytes = new Uint8Array(8)
  crypto.getRandomValues(bytes)
  form.realityShortId = Array.from(bytes).map(b => b.toString(16).padStart(2, '0')).join('')
}

async function generateRealityKeys() {
  try {
    const res: any = await nodeAPI.generateRealityKeys()
    form.realityPrivateKey = res.privateKey
    form.realityPublicKey = res.publicKey
    ElMessage.success('密钥对已生成')
  } catch (error) {
    console.error(error)
  }
}

async function toggleNode(row: any) {
  try {
    await nodeAPI.toggle(row.id)
    ElMessage.success('节点状态已更新')
  } catch (error) {
    console.error(error)
  }
}

async function deleteNode(row: any) {
  await ElMessageBox.confirm('确定要删除该节点吗？', '提示', {
    type: 'warning',
  })
  try {
    await nodeAPI.delete(row.id)
    ElMessage.success('节点删除成功')
    loadNodes()
  } catch (error) {
    console.error(error)
  }
}
</script>

<style scoped>
.nodes {
  padding: 20px;
}

.el-collapse-item__content {
  padding-bottom: 10px;
}
</style>
