<template>
  <div class="servers">
    <el-card>
      <template #header>
        <div style="display: flex; justify-content: space-between; align-items: center">
          <span>Xray API服务管理</span>
          <el-button type="primary" @click="showAddDialog">添加服务</el-button>
        </div>
      </template>

      <el-table :data="servers" style="width: 100%">
        <el-table-column prop="id" label="ID" width="80" />
        <el-table-column prop="name" label="服务名称" width="150" />
        <el-table-column prop="host" label="API 地址" width="200" />
        <el-table-column prop="xrayApiPort" label="API 端口" width="100" />
        <el-table-column prop="isEnabled" label="状态" width="100">
          <template #default="{ row }">
            <el-tag :type="row.isEnabled ? 'success' : 'info'">
              {{ row.isEnabled ? '启用' : '禁用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="isOnline" label="在线" width="80">
          <template #default="{ row }">
            <el-tag :type="row.isOnline ? 'success' : 'danger'">
              {{ row.isOnline ? '在线' : '离线' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="description" label="描述" width="200" />
        <el-table-column label="操作" width="350">
          <template #default="{ row }">
            <el-button size="small" @click="showEditDialog(row)">编辑</el-button>
            <el-button size="small" type="success" @click="viewNode(row)">节点查看</el-button>
            <el-button size="small" type="primary" @click="syncToServer(row)">同步配置</el-button>
            <el-button size="small" type="danger" @click="deleteServer(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog v-model="dialogVisible" :title="isEdit ? '编辑服务' : '添加服务'" width="500px">
      <el-form ref="formRef" :model="form" :rules="rules" label-width="100px">
        <el-form-item label="服务名称" prop="name">
          <el-input v-model="form.name" placeholder="例如：香港节点" />
        </el-form-item>
        <el-form-item label="API 地址" prop="host">
          <el-input v-model="form.host" placeholder="IP 地址或域名" />
        </el-form-item>
        <el-form-item label="API 端口" prop="xrayApiPort">
          <el-input-number v-model="form.xrayApiPort" :min="1" :max="65535" />
        </el-form-item>
        <el-form-item label="API Key">
          <div style="display: flex; gap: 8px; width: 100%;">
            <el-input v-model="form.xrayApiKey" placeholder="可选" style="flex: 1;" />
            <el-button @click="generateApiKey" title="随机生成">
              <el-icon><Refresh /></el-icon> 随机
            </el-button>
          </div>
        </el-form-item>
        <el-form-item label="描述">
          <el-input v-model="form.description" type="textarea" :rows="2" />
        </el-form-item>
        <el-form-item label="启用状态">
          <el-switch v-model="form.isEnabled" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" @click="submitForm" :loading="submitting">确定</el-button>
      </template>
    </el-dialog>

    <!-- 节点查看对话框 -->
    <el-dialog v-model="nodeDialogVisible" title="节点查看" width="90vw" top="3vh" :close-on-click-modal="false" :destroy-on-close="true" class="node-dialog">
      <div v-if="nodeLoading" style="text-align: center; padding: 60px 20px;">
        <el-icon :size="40" class="is-loading" color="#409eff"><Loading /></el-icon>
        <p style="margin-top: 16px; color: #909399; font-size: 14px;">正在查询节点信息，请稍候...</p>
      </div>

      <div v-else-if="nodeError">
        <el-alert :title="nodeError.title" type="error" :description="nodeError.message" show-icon :closable="false" style="margin-bottom: 16px;" />
        <div style="padding: 14px 16px; background: #fef0f0; border-radius: 6px; font-size: 13px; color: #606266; border: 1px solid #fde2e2;">
          <p><b>排查建议：</b></p>
          <ul style="margin: 8px 0 0 20px; line-height: 1.8;">
            <li>确认远程服务器上 Xray 正在运行</li>
            <li>确认 Xray 配置中启用了 API 功能，且 API 端口为 {{ nodeResult?.serverPort || 10085 }}</li>
            <li>检查防火墙是否允许该端口的入站连接</li>
            <li>确认 API 地址和端口配置正确</li>
          </ul>
        </div>
      </div>

      <div v-else-if="!nodeResult" style="text-align: center; padding: 40px; color: #909399;">暂无节点信息</div>
      <div v-else>
        <!-- ===== 顶部概览栏 ===== -->
        <div class="node-overview">
          <span class="ov-item"><b>服务器：</b>{{ nodeResult.serverName }}</span>
          <span class="ov-item"><b>地址：</b>{{ nodeResult.serverHost }}:{{ nodeResult.serverPort }}</span>
          <span class="ov-item">
            <b>状态：</b>
            <el-tag :type="nodeResult.serverOnline ? 'success' : 'danger'" size="small">{{ nodeResult.serverOnline ? '在线' : '离线' }}</el-tag>
          </span>
          <span class="ov-item" v-if="nodeResult.latencyMs !== undefined">
            <b>延迟：</b>
            <el-tag :type="latencyTagType(nodeResult.latencyMs)" size="small" effect="dark">{{ formatLatency(nodeResult.latencyMs) }}</el-tag>
          </span>
          <span class="ov-item">
            <b>节点入站：</b>
            <el-tag type="primary" size="small">{{ nodeResult.nodeInbounds?.length || 0 }} 个</el-tag>
          </span>
          <span class="ov-item" v-if="nodeResult.totalUsers !== undefined">
            <b>用户：</b>
            <el-tag type="success" size="small">{{ nodeResult.totalUsers }} 个</el-tag>
          </span>
          <span class="ov-item" v-if="nodeResult.timestamp">
            <b>查询时间：</b>{{ formatTimestamp(nodeResult.timestamp) }}
          </span>
        </div>

        <!-- ===== 节点入站列表 ===== -->
        <template v-if="(nodeResult.nodeInbounds?.length || 0) > 0">
          <div class="inbound-card" v-for="(ib, idx) in nodeResult.nodeInbounds" :key="'node-'+(ib.tag || idx)">
            <!-- 入站头部 -->
            <div class="inbound-header">
              <div>
                <span class="inbound-tag-name">{{ ib.tag }}</span>
                <el-tag size="small" class="inbound-protocol-tag">{{ ib.protocol?.toUpperCase() || 'UNKNOWN' }}</el-tag>
                <span class="inbound-port" :title="'端口: ' + ib.port">:{{ ib.port }}</span>
              </div>
              <el-tag size="small" :type="getClientCount(ib) > 0 ? 'success' : 'info'">{{ getClientCount(ib) }} 用户</el-tag>
            </div>

            <!-- 入站内容区 -->
            <div class="inbound-body">
              <!-- 基本信息行 -->
              <div class="info-section">
                <div class="info-grid-4">
                  <div class="info-item">
                    <span class="info-label">协议</span>
                    <span class="info-value">{{ ib.protocol }}</span>
                  </div>
                  <div class="info-item">
                    <span class="info-label">传输方式</span>
                    <span class="info-value">{{ ib.streamSettings?.network || '-' }}</span>
                  </div>
                  <div class="info-item">
                    <span class="info-label">Decryption</span>
                    <span class="info-value">
                      <el-tag v-if="ib.settings?.decryption" type="info" size="small">{{ ib.settings.decryption }}</el-tag>
                      <span v-else class="info-dash">-</span>
                    </span>
                  </div>
                  <div class="info-item">
                    <span class="info-label">监听地址</span>
                    <span class="info-value">{{ ib.listen || '0.0.0.0' }}</span>
                  </div>
                </div>
              </div>

              <!-- 传输层详情 (根据传输方式显示) -->
              <div class="info-section" v-if="ib.streamSettings?.network">
                <div class="section-title">
                  <el-icon><Connection /></el-icon> 传输层配置 ({{ ib.streamSettings.network.toUpperCase() }})
                </div>
                <div class="transport-details">
                  <!-- TCP -->
                  <template v-if="ib.streamSettings.network === 'tcp'">
                    <div class="info-grid-3">
                      <div class="info-item">
                        <span class="info-label">Header Type</span>
                        <span class="info-value">{{ ib.streamSettings.tcpSettings?.header?.type || 'none' }}</span>
                      </div>
                      <div class="info-item" v-if="ib.streamSettings.tcpSettings?.header?.type === 'http'">
                        <span class="info-label">Host</span>
                        <span class="info-value">{{ ib.streamSettings.tcpSettings.header?.request?.headers?.Host?.join(', ') || '-' }}</span>
                      </div>
                      <div class="info-item" v-if="ib.streamSettings.tcpSettings?.header?.type === 'http'">
                        <span class="info-label">Path</span>
                        <span class="info-value">{{ ib.streamSettings.tcpSettings.header?.request?.path?.join(', ') || '/' }}</span>
                      </div>
                    </div>
                  </template>

                  <!-- WebSocket -->
                  <template v-if="ib.streamSettings.network === 'ws'">
                    <div class="info-grid-2">
                      <div class="info-item">
                        <span class="info-label">Path</span>
                        <span class="info-value mono">{{ ib.streamSettings.wsSettings?.path || '/' }}</span>
                      </div>
                      <div class="info-item">
                        <span class="info-label">Host</span>
                        <span class="info-value">{{ ib.streamSettings.wsSettings?.headers?.Host || '-' }}</span>
                      </div>
                    </div>
                  </template>

                  <!-- HTTP/2 -->
                  <template v-if="ib.streamSettings.network === 'h2'">
                    <div class="info-grid-2">
                      <div class="info-item">
                        <span class="info-label">Path</span>
                        <span class="info-value mono">{{ ib.streamSettings.httpSettings?.path || '/' }}</span>
                      </div>
                      <div class="info-item">
                        <span class="info-label">Host</span>
                        <span class="info-value">{{ ib.streamSettings.httpSettings?.host?.join(', ') || '-' }}</span>
                      </div>
                    </div>
                  </template>

                  <!-- gRPC -->
                  <template v-if="ib.streamSettings.network === 'grpc'">
                    <div class="info-grid-3">
                      <div class="info-item">
                        <span class="info-label">ServiceName</span>
                        <span class="info-value mono">{{ ib.streamSettings.grpcSettings?.serviceName || '-' }}</span>
                      </div>
                      <div class="info-item">
                        <span class="info-label">Multi Mode</span>
                        <span class="info-value">{{ ib.streamSettings.grpcSettings?.multiMode ? '是' : '否' }}</span>
                      </div>
                      <div class="info-item">
                        <span class="info-label">Idle Timeout</span>
                        <span class="info-value">{{ ib.streamSettings.grpcSettings?.idle_timeout || 0 }}s</span>
                      </div>
                      <div class="info-item">
                        <span class="info-label">Health Check</span>
                        <span class="info-value">{{ ib.streamSettings.grpcSettings?.health_check ? '是' : '否' }}</span>
                      </div>
                      <div class="info-item">
                        <span class="info-label">Permit W/o Stream</span>
                        <span class="info-value">{{ ib.streamSettings.grpcSettings?.permit_without_stream ? '是' : '否' }}</span>
                      </div>
                    </div>
                  </template>

                  <!-- QUIC -->
                  <template v-if="ib.streamSettings.network === 'quic'">
                    <div class="info-grid-3">
                      <div class="info-item">
                        <span class="info-label">加密</span>
                        <span class="info-value">{{ ib.streamSettings.quicSettings?.security || 'none' }}</span>
                      </div>
                      <div class="info-item">
                        <span class="info-label">Key</span>
                        <span class="info-value mono">{{ ib.streamSettings.quicSettings?.key || '-' }}</span>
                      </div>
                      <div class="info-item">
                        <span class="info-label">Header</span>
                        <span class="info-value">{{ ib.streamSettings.quicSettings?.header?.type || 'srtp' }}</span>
                      </div>
                    </div>
                  </template>

                  <!-- HTTPUpgrade -->
                  <template v-if="ib.streamSettings.network === 'httpupgrade'">
                    <div class="info-grid-2">
                      <div class="info-item">
                        <span class="info-label">Host</span>
                        <span class="info-value">{{ ib.streamSettings.httpupgradeSettings?.host || '-' }}</span>
                      </div>
                      <div class="info-item">
                        <span class="info-label">Path</span>
                        <span class="info-value mono">{{ ib.streamSettings.httpupgradeSettings?.path || '/' }}</span>
                      </div>
                    </div>
                  </template>

                  <!-- SplitHTTP -->
                  <template v-if="ib.streamSettings.network === 'splithttp'">
                    <div class="info-grid-3">
                      <div class="info-item">
                        <span class="info-label">Host</span>
                        <span class="info-value">{{ ib.streamSettings.splithttpSettings?.host || '-' }}</span>
                      </div>
                      <div class="info-item">
                        <span class="info-label">Path</span>
                        <span class="info-value mono">{{ ib.streamSettings.splithttpSettings?.path || '/' }}</span>
                      </div>
                      <div class="info-item">
                        <span class="info-label">Mode</span>
                        <span class="info-value">{{ ib.streamSettings.splithttpSettings?.mode || '-' }}</span>
                      </div>
                    </div>
                  </template>

                  <!-- XHTTP -->
                  <template v-if="ib.streamSettings.network === 'xhttp'">
                    <div class="info-grid-3">
                      <div class="info-item">
                        <span class="info-label">Host</span>
                        <span class="info-value">{{ ib.streamSettings.xhttpSettings?.host || '-' }}</span>
                      </div>
                      <div class="info-item">
                        <span class="info-label">Path</span>
                        <span class="info-value mono">{{ ib.streamSettings.xhttpSettings?.path || '/' }}</span>
                      </div>
                      <div class="info-item">
                        <span class="info-label">Mode</span>
                        <span class="info-value">{{ ib.streamSettings.xhttpSettings?.mode || '-' }}</span>
                      </div>
                      <div class="info-item">
                        <span class="info-label">ScrambleX</span>
                        <span class="info-value mono">{{ ib.streamSettings.xhttpSettings?.scrambleX || '-' }}</span>
                      </div>
                      <div class="info-item" v-if="ib.streamSettings.xhttpSettings?.extra">
                        <span class="info-label">Extra</span>
                        <span class="info-value mono" :title="ib.streamSettings.xhttpSettings.extra">{{ ib.streamSettings.xhttpSettings.extra }}</span>
                      </div>
                    </div>
                  </template>
                </div>
              </div>

              <!-- 安全层详情 (TLS / REALITY) -->
              <div class="info-section">
                <div class="section-title">
                  <el-icon><Lock /></el-icon> 安全层配置
                </div>

                <div v-if="!ib.streamSettings?.security" class="info-value info-dash">未配置安全层</div>

                <!-- TLS -->
                <template v-if="ib.streamSettings?.security && (ib.streamSettings.security === 'tls' || ib.streamSettings.security.includes('tls'))">
                  <el-tag type="success" size="small" class="security-badge">TLS</el-tag>
                  <div class="info-grid-3" style="margin-top: 8px;">
                    <div class="info-item">
                      <span class="info-label">SNI (ServerName)</span>
                      <span class="info-value">{{ ib.streamSettings.tlsSettings?.serverName || '-' }}</span>
                    </div>
                    <div class="info-item">
                      <span class="info-label">Fingerprint</span>
                      <span class="info-value">{{ ib.streamSettings.tlsSettings?.fingerprint || '-' }}</span>
                    </div>
                    <div class="info-item">
                      <span class="info-label">ALPN</span>
                      <span class="info-value">
                        <el-tag v-for="a in ib.streamSettings.tlsSettings?.alpn || []" :key="a" size="small" style="margin-right: 4px;">{{ a }}</el-tag>
                        <span v-if="!(ib.streamSettings.tlsSettings?.alpn?.length)" class="info-dash">-</span>
                      </span>
                    </div>
                    <div class="info-item">
                      <span class="info-label">Allow Insecure</span>
                      <span class="info-value">
                        <el-tag :type="ib.streamSettings.tlsSettings?.allowInsecure ? 'danger' : 'success'" size="small">
                          {{ ib.streamSettings.tlsSettings?.allowInsecure ? '是' : '否' }}
                        </el-tag>
                      </span>
                    </div>
                    <div class="info-item">
                      <span class="info-label">Session Resumption</span>
                      <span class="info-value">{{ ib.streamSettings.tlsSettings?.sessionResumption ? '是' : '否' }}</span>
                    </div>
                  </div>
                </template>

                <!-- REALITY -->
                <template v-if="ib.streamSettings?.security && ib.streamSettings.security.includes('reality')">
                  <el-tag type="warning" size="small" class="security-badge">REALITY</el-tag>
                  <div class="info-grid-4" style="margin-top: 8px;">
                    <div class="info-item">
                      <span class="info-label">Dest</span>
                      <span class="info-value mono">{{ ib.streamSettings.realitySettings?.dest || '-' }}</span>
                    </div>
                    <div class="info-item">
                      <span class="info-label">Xver</span>
                      <span class="info-value">{{ ib.streamSettings.realitySettings?.xver ?? 0 }}</span>
                    </div>
                    <div class="info-item">
                      <span class="info-label">Type</span>
                      <span class="info-value mono">{{ ib.streamSettings.realitySettings?.type || '-' }}</span>
                    </div>
                    <div class="info-item">
                      <span class="info-label">Show</span>
                      <span class="info-value">
                        <el-tag :type="ib.streamSettings.realitySettings?.show ? 'success' : 'info'" size="small">
                          {{ ib.streamSettings.realitySettings?.show ? '是' : '否' }}
                        </el-tag>
                      </span>
                    </div>
                    <div class="info-item">
                      <span class="info-label">Fingerprint</span>
                      <span class="info-value">{{ ib.streamSettings.realitySettings?.fingerprint || '-' }}</span>
                    </div>
                    <div class="info-item">
                      <span class="info-label">ServerNames</span>
                      <span class="info-value">
                        <template v-if="ib.streamSettings.realitySettings?.serverNames?.length">
                          <el-tag v-for="sn in ib.streamSettings.realitySettings.serverNames" :key="sn" size="small" style="margin-right: 4px;">{{ sn }}</el-tag>
                        </template>
                        <span v-else class="info-dash">-</span>
                      </span>
                    </div>
                    <div class="info-item">
                      <span class="info-label">PrivateKey</span>
                      <span class="info-value mono" :title="ib.streamSettings.realitySettings?.privateKey || ''">{{ ib.streamSettings.realitySettings?.privateKey || '-' }}</span>
                    </div>
                    <div class="info-item">
                      <span class="info-label">PublicKey</span>
                      <span class="info-value mono" :title="ib.streamSettings.realitySettings?.publicKey || ''">{{ ib.streamSettings.realitySettings?.publicKey || '-' }}</span>
                    </div>
                    <div class="info-item">
                      <span class="info-label">ShortIds</span>
                      <span class="info-value mono">
                        <template v-if="ib.streamSettings.realitySettings?.shortIds?.length">
                          <el-tag v-for="sid in ib.streamSettings.realitySettings.shortIds" :key="sid" size="small" type="info" style="margin-right: 4px;">{{ sid }}</el-tag>
                        </template>
                        <span v-else class="info-dash">-</span>
                      </span>
                    </div>
                    <div class="info-item">
                      <span class="info-label">SpiderX</span>
                      <span class="info-value mono">{{ ib.streamSettings.realitySettings?.spiderX || '/' }}</span>
                    </div>
                    <div class="info-item" v-if="ib.streamSettings.realitySettings?.spiderY?.length">
                      <span class="info-label">SpiderY</span>
                      <span class="info-value mono">[{{ ib.streamSettings.realitySettings.spiderY.join(', ') }}]</span>
                    </div>
                    <div class="info-item">
                      <span class="info-label">MinClientVer</span>
                      <span class="info-value mono">{{ ib.streamSettings.realitySettings?.minClientVer || '-' }}</span>
                    </div>
                    <div class="info-item">
                      <span class="info-label">MaxClientVer</span>
                      <span class="info-value mono">{{ ib.streamSettings.realitySettings?.maxClientVer || '-' }}</span>
                    </div>
                    <div class="info-item">
                      <span class="info-label">MaxTimeDiff</span>
                      <span class="info-value mono">{{ ib.streamSettings.realitySettings?.maxTimeDiff || '-' }}</span>
                    </div>
                    <div class="info-item" v-if="ib.streamSettings.realitySettings?.masterKeyLog">
                      <span class="info-label">MasterKeyLog</span>
                      <span class="info-value mono" :title="ib.streamSettings.realitySettings.masterKeyLog">{{ ib.streamSettings.realitySettings.masterKeyLog }}</span>
                    </div>
                  </div>
                </template>
              </div>

              <!-- Sniffing (始终显示) -->
              <div class="info-section">
                <div class="section-title">
                  <el-icon><Search /></el-icon> Sniffing 配置
                </div>
                <div class="info-grid-3">
                  <div class="info-item">
                    <span class="info-label">Enabled</span>
                    <span class="info-value">
                      <el-tag :type="(ib.sniffing?.enabled ?? true) ? 'success' : 'info'" size="small">
                        {{ ib.sniffing?.enabled ?? true ? '是' : '否' }}
                      </el-tag>
                    </span>
                  </div>
                  <div class="info-item">
                    <span class="info-label">Route Only</span>
                    <span class="info-value">
                      <el-tag :type="(ib.sniffing?.routeOnly ?? true) ? '' : 'info'" size="small">
                        {{ ib.sniffing?.routeOnly ?? true ? '是' : '否' }}
                      </el-tag>
                    </span>
                  </div>
                  <div class="info-item">
                    <span class="info-label">Dest Override</span>
                    <span class="info-value">
                      <template v-if="ib.sniffing?.destOverride?.length">
                        <el-tag v-for="d in ib.sniffing.destOverride" :key="d" size="small" style="margin-right: 4px;">{{ d }}</el-tag>
                      </template>
                      <span v-else class="info-dash">默认 (http, tls)</span>
                    </span>
                  </div>
                  <div class="info-item" v-if="ib.sniffing?.metadataOnly !== undefined">
                    <span class="info-label">Metadata Only</span>
                    <span class="info-value">{{ ib.sniffing.metadataOnly ? '是' : '否' }}</span>
                  </div>
                </div>
              </div>

              <!-- 用户列表 -->
              <div class="info-section" v-if="getAllClients(ib).length > 0">
                <div class="section-title">
                  <el-icon><User /></el-icon> 用户列表 ({{ getAllClients(ib).length }})
                </div>
                <el-table :data="getAllClients(ib)" border size="small" style="width: 100%">
                  <el-table-column type="index" label="#" width="40" />
                  <el-table-column label="Email" min-width="140">
                    <template #default="{ row }">{{ row.email || '-' }}</template>
                  </el-table-column>
                  <el-table-column label="ID (UUID / Password)" min-width="240">
                    <template #default="{ row }">
                      <span class="mono" :title="row.id">{{ row.id || '-' }}</span>
                    </template>
                  </el-table-column>
                  <el-table-column label="Flow" width="160">
                    <template #default="{ row }">
                      <el-tag v-if="row.flow" type="warning" size="small">{{ row.flow }}</el-tag>
                      <span v-else class="info-dash">-</span>
                    </template>
                  </el-table-column>
                  <el-table-column label="上行" width="120">
                    <template #default="{ row }">
                      <el-tag v-if="row.up !== undefined && row.up > 0" type="primary" size="small">{{ formatTraffic(row.up) }}</el-tag>
                      <span v-else class="info-dash">0 B</span>
                    </template>
                  </el-table-column>
                  <el-table-column label="下行" width="120">
                    <template #default="{ row }">
                      <el-tag v-if="row.down !== undefined && row.down > 0" type="success" size="small">{{ formatTraffic(row.down) }}</el-tag>
                      <span v-else class="info-dash">0 B</span>
                    </template>
                  </el-table-column>
                </el-table>
              </div>
            </div>
          </div>
        </template>

        <!-- ===== 用户流量总览 ===== -->
        <template v-if="nodeResult.users && nodeResult.users.length > 0">
          <div class="traffic-overview-card">
            <div class="traffic-overview-header">
              <el-icon><User /></el-icon> 用户流量统计 ({{ nodeResult.users.length }})
            </div>
            <div class="traffic-overview-body">
              <el-table :data="nodeResult.users" border size="small" style="width: 100%">
                <el-table-column type="index" label="#" width="40" />
                <el-table-column label="Email / 标识" min-width="200">
                  <template #default="{ row }">{{ row.email }}</template>
                </el-table-column>
                <el-table-column label="上行流量" width="140">
                  <template #default="{ row }">
                    <el-tag type="primary" size="small">{{ formatTraffic(row.up) }}</el-tag>
                  </template>
                </el-table-column>
                <el-table-column label="下行流量" width="140">
                  <template #default="{ row }">
                    <el-tag type="success" size="small">{{ formatTraffic(row.down) }}</el-tag>
                  </template>
                </el-table-column>
                <el-table-column label="总流量" width="140">
                  <template #default="{ row }">
                    <el-tag type="warning" size="small">{{ formatTraffic(row.total) }}</el-tag>
                  </template>
                </el-table-column>
              </el-table>
            </div>
          </div>
        </template>

        <!-- 没有节点入站时的提示 -->
        <div v-if="!nodeResult.nodeInbounds || nodeResult.nodeInbounds.length === 0" style="text-align: center; padding: 40px; color: #909399;">
          <el-icon :size="48"><Connection /></el-icon>
          <p style="margin-top: 12px;">未找到节点入站配置</p>
          <p style="font-size: 12px;">可以尝试同步配置后重新查看</p>
        </div>
      </div>

      <template #footer>
        <el-button @click="refreshNodeResult" :loading="nodeLoading" :disabled="!nodeResult || nodeError">
          <el-icon><Refresh /></el-icon> 刷新
        </el-button>
        <el-button :disabled="nodeLoading" @click="nodeDialogVisible = false">关闭</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, onMounted, nextTick } from 'vue'
import { serverAPI } from '@/api'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Loading, Refresh, User, Connection, Lock, Search } from '@element-plus/icons-vue'
import type { FormInstance, FormRules } from 'element-plus'

const servers = ref<any[]>([])
const dialogVisible = ref(false)
const isEdit = ref(false)
const editingId = ref(0)
const submitting = ref(false)
const nodeDialogVisible = ref(false)
const nodeResult = ref<any>(null)
const nodeError = ref<{ title: string; message: string } | null>(null)
const nodeLoading = ref(false)

const currentNodeRow = ref<any>(null)

const form = reactive({
  name: '',
  host: '',
  xrayApiPort: 10085,
  xrayApiKey: '',
  description: '',
  isEnabled: true,
})

const rules = reactive<FormRules>({
  name: [{ required: true, message: '请输入服务名称', trigger: 'blur' }],
  host: [{ required: true, message: '请输入 API 地址', trigger: 'change' }],
})

const formRef = ref<FormInstance>()

onMounted(loadServers)

async function loadServers() {
  try {
    servers.value = await serverAPI.list()
  } catch (error) {
    console.error(error)
  }
}

function generateApiKey() {
  const chars = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789'
  let result = ''
  for (let i = 0; i < 32; i++) {
    result += chars.charAt(Math.floor(Math.random() * chars.length))
  }
  form.xrayApiKey = result
  ElMessage.success('API Key 已生成')
}

function showAddDialog() {
  isEdit.value = false
  Object.assign(form, { name: '', host: '', xrayApiPort: 10085, xrayApiKey: '', description: '', isEnabled: true })
  dialogVisible.value = true
}

function showEditDialog(row: any) {
  isEdit.value = true
  editingId.value = row.id
  Object.assign(form, {
    name: row.name,
    host: row.host,
    xrayApiPort: row.xrayApiPort || 10085,
    xrayApiKey: row.xrayApiKey || '',
    description: row.description || '',
    isEnabled: row.isEnabled,
  })
  dialogVisible.value = true
}

async function submitForm() {
  if (!formRef.value) return
  await formRef.value.validate(async (valid) => {
    if (valid) {
      submitting.value = true
      try {
        if (isEdit.value) {
          await serverAPI.update(editingId.value, form)
          ElMessage.success('服务更新成功')
        } else {
          await serverAPI.create(form)
          ElMessage.success('服务添加成功')
        }
        dialogVisible.value = false
        loadServers()
      } catch (error) {
        console.error(error)
      } finally {
        submitting.value = false
      }
    }
  })
}

async function viewNode(row: any) {
  nodeLoading.value = true
  nodeResult.value = null
  nodeError.value = null
  currentNodeRow.value = row
  nodeDialogVisible.value = true
  try {
    const res: any = await serverAPI.viewNode(row.id)
    console.log('[ViewNode] Raw response:', JSON.stringify(res, null, 2))

    if (res.success === false) {
      throw new Error(res.error || '查询节点失败')
    }

    const srv = res.server || row
    const data = JSON.parse(JSON.stringify({
      message: res.message || '查询成功',
      serverName: srv.name || '',
      serverHost: srv.host || srv.Host || '',
      serverPort: srv.xrayApiPort || srv.XrayAPIPort || 10085,
      serverOnline: srv.isOnline ?? srv.IsOnline ?? true,
      latencyMs: res.latencyMs !== undefined ? res.latencyMs : undefined,
      timestamp: res.timestamp || undefined,
      totalUsers: res.totalUsers || 0,
      inboundTags: Array.isArray(res.inbound_tags) ? res.inbound_tags : [],
      nodeInbounds: Array.isArray(res.nodeInbounds) ? res.nodeInbounds : (Array.isArray(res.inbounds) ? res.inbounds : []),
      userList: Array.isArray(res.users) ? res.users : [],
      users: Array.isArray(res.users) ? res.users : [],
    }))
    nodeResult.value = data
    await nextTick()
    console.log('[ViewNode] After nextTick, nodeResult:', JSON.stringify(nodeResult.value, null, 2))
    ElMessage.success(data.message)
  } catch (error: any) {
    console.error('[ViewNode] Error:', error)
    const msg = error?.response?.data?.error || error?.message || '查询节点失败'
    nodeError.value = {
      title: '查询失败',
      message: msg,
    }
    const srv = row
    nodeResult.value = JSON.parse(JSON.stringify({
      serverName: srv.name || '',
      serverHost: srv.host || '',
      serverPort: srv.xrayApiPort || srv.XrayAPIPort || 10085,
    }))
  } finally {
    nodeLoading.value = false
  }
}

function refreshNodeResult() {
  if (currentNodeRow.value) {
    viewNode(currentNodeRow.value)
  }
}

function formatLatency(ms: number | undefined): string {
  if (ms === undefined || ms === null) return '-'
  if (ms < 1) return ms.toFixed(2) + ' ms'
  return ms.toFixed(1) + ' ms'
}

function latencyTagType(ms: number | undefined): string {
  if (ms === undefined || ms === null) return 'info'
  if (ms < 50) return 'success'
  if (ms < 150) return ''
  if (ms < 300) return 'warning'
  return 'danger'
}

function formatTimestamp(ts: number): string {
  if (!ts) return '-'
  const d = new Date(ts * 1000)
  return d.toLocaleString('zh-CN', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  })
}

async function syncToServer(row: any) {
  try {
    await serverAPI.sync(row.id)
    ElMessage.success('配置同步成功')
    loadServers()
  } catch (error) {
    ElMessage.error('配置同步失败')
  }
}

function formatTraffic(bytes: number): string {
  if (!bytes || bytes === 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']
  let unitIndex = 0
  let size = Math.abs(bytes)
  while (size >= 1024 && unitIndex < units.length - 1) {
    size /= 1024
    unitIndex++
  }
  return `${size.toFixed(2)} ${units[unitIndex]}`
}

async function deleteServer(row: any) {
  await ElMessageBox.confirm('确定要删除该服务吗？', '提示', {
    type: 'warning',
  })
  try {
    await serverAPI.delete(row.id)
    ElMessage.success('服务删除成功')
    loadServers()
  } catch (error) {
    console.error(error)
  }
}

/* ---------- 嵌套结构辅助函数 ---------- */

function getClientCount(ib: any): number {
  const settings = ib?.settings
  if (!settings) return 0
  return (settings.clients?.length || 0) + (settings.users?.length || 0)
}

function getAllClients(ib: any): any[] {
  const settings = ib?.settings
  if (!settings) return []
  return [...(settings.clients || []), ...(settings.users || [])]
}

function getSNI(ib: any): string {
  const stream = ib?.streamSettings
  if (!stream) return '-'
  if (stream.tlsSettings?.serverName) return stream.tlsSettings.serverName
  const sNames = stream.realitySettings?.serverNames
  if (sNames && sNames.length) return sNames[0]
  return '-'
}
</script>

<style scoped>
.servers {
  padding: 20px;
}

/* ===== 节点概览栏 ===== */
.node-overview {
  display: flex;
  flex-wrap: wrap;
  gap: 12px 20px;
  padding: 12px 16px;
  background: linear-gradient(135deg, #f0f9ff, #e0f2fe);
  border-radius: 8px;
  border: 1px solid #bae6fd;
  margin-bottom: 16px;
  font-size: 13px;
  line-height: 1.6;
}
.ov-item {
  white-space: nowrap;
}

/* ===== 入站卡片 ===== */
.inbound-card {
  border: 1px solid #e4e7ed;
  border-radius: 8px;
  margin-bottom: 12px;
  overflow: hidden;
  background: #fff;
  transition: box-shadow 0.2s;
}
.inbound-card:hover {
  box-shadow: 0 2px 12px rgba(0, 0, 0, 0.08);
}

.inbound-header {
  padding: 10px 16px;
  background: linear-gradient(90deg, #f0f9ff, #f5f7fa);
  border-bottom: 1px solid #e4e7ed;
  font-weight: 600;
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 14px;
}
.inbound-tag-name {
  font-weight: 700;
  color: #303133;
  margin-right: 8px;
}
.inbound-protocol-tag {
  margin-right: 6px;
}
.inbound-port {
  color: #909399;
  font-weight: 400;
  font-family: 'Courier New', monospace;
}

.inbound-body {
  padding: 12px 16px;
}

/* ===== 信息区块 ===== */
.info-section {
  padding: 10px 0;
  border-bottom: 1px dashed #f0f0f0;
}
.info-section:last-child {
  border-bottom: none;
}

.section-title {
  font-size: 13px;
  font-weight: 600;
  color: #606266;
  margin-bottom: 8px;
  display: flex;
  align-items: center;
  gap: 4px;
}

/* ===== 信息网格 ===== */
.info-grid-2 {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 8px 16px;
}
.info-grid-3 {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 8px 16px;
}
.info-grid-4 {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 8px 16px;
}

.info-item {
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.info-label {
  font-size: 11px;
  color: #909399;
  margin-bottom: 2px;
  text-transform: uppercase;
  letter-spacing: 0.3px;
}
.info-value {
  font-size: 13px;
  color: #303133;
  word-break: break-all;
}
.info-dash {
  color: #c0c4cc;
}
.mono {
  font-family: 'Courier New', Consolas, monospace;
  font-size: 12px;
}

.security-badge {
  margin-right: 8px;
}

.transport-details {
  margin-top: 4px;
}

/* ===== 流量总览 ===== */
.traffic-overview-card {
  border: 1px solid #e4e7ed;
  border-radius: 8px;
  margin-top: 16px;
  overflow: hidden;
  background: #fff;
}
.traffic-overview-header {
  padding: 10px 16px;
  background: linear-gradient(90deg, #f0f9ff, #f5f7fa);
  border-bottom: 1px solid #e4e7ed;
  font-weight: 600;
  font-size: 14px;
  display: flex;
  align-items: center;
  gap: 6px;
}
.traffic-overview-body {
  padding: 12px 16px;
}

/* ===== 对话框滚动 ===== */
.node-dialog :deep(.el-dialog__body) {
  max-height: 75vh;
  overflow-y: auto;
  padding: 16px 20px;
}
</style>
