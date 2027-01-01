# 56.7.15.0 修复增量（接续 PR #2 的 Stage77 版本）

PR #2 已由维护者合并，本次为独立接续 PR，基于已合并的上游 30d0e9a，不重复提交旧 PR 的内容，也不覆盖其说明或上游维护者修复。以下按实际实现列出，区分服务器事务/协议专项验证与客户端实机反馈。测试使用合成事务与本地合法来源，仅验证通用功能。

## 优先修复：选角后提示网络连接中断

已定位并复现一条服务端主动断开连接的明确路径。上游 `30d0e9a` 的 `server/cmd/channelprobe/entry_selection_state.go` 中 `deferSelectionSupplementalInventory567` 把所有补充库存通知统一要求至少 5 字节，但原生 N13 辟邪玉栏（space47）使用 1 字节栏位和 2 字节计数、后接每件 212 字节记录的格式；空栏合法报文恰为三个字节 `2f 00 00`。旧判断错误拒绝空栏，实际选角入口记录 `selection_early_inventory_error`（错误 `invalid supplemental selection inventory odd_inventory_restored`），随后返回失败并关闭连接。

本次只对 space47 单独按原生格式验证：至少三个字节，并严格满足 `3 + 212 × count`；个人金库等其他库存仍沿用原校验。不跳过空栏通知，避免重选时显示上一角色残留的辟邪玉；畸形报文仍被拒绝。对照验证使用同一测试环境和上游原始函数：空栏测试、真实角色快照投影测试在上游原始函数下均失败，换为本次修复后两项均通过；上游新增的重选/写失败重试/轮询缓存、金库归属、共享材料事务、克隆装扮兼容专项也全部通过。本次已复现此服务端缺陷；尚未取得维护者实际遇到的断线日志，仍需用上述错误关键词核对其环境是否属于同一故障。

## 与维护者本次合并的兼容边界

维护者在合并 PR #2 时已修复账号金库、共享材料和克隆装扮的兼容行为；这些原样保留，不作为本次重复贡献。

重选角色库存刷新与本次星蕴石十三项余额有一处实际冲突，按上游 `entryInventorySyncCN` 保留角色选择作用域、失败不缓存和1秒轮询限速；额外将通用余额纳入同一 N2836 104B 摘要判定，只有实际变化才发，重选同一角色即使余额完全相同仍重新发送。新增 TestEntryInventorySyncCNCommonShards，并保留上游原重选、写失败及轮询测试。世界领主保留上游命名字段初始化，只接新增礼盒批处理；不重提其原修复。

## 一、角色、疲劳、通行券与初次登录

- **黑钻**：此前已有黑钻权益，但角色列表将疲劳一并显示为普通疲劳，而且其他角色未按账号状态继承额外容量。以有效账号契约原生期限、N66、N2 选角字段为依据；普通容量156、额外32，总188；先使用额外疲劳，例如使用72点时显示116+0。每日刷新/失效后恢复普通上限，保留真实已消耗疲劳，不叠加到220。文件：characters/black_diamond567.go、fatigue_daily.go、gamewire/black_diamond567.go、channelprobe/main.go。测试：TestBlackDiamondRoster567、TestBlackDiamondMigrated567、TestBlackDiamondN66Migrated567。疲劳分项实机反馈已正确，其他角色/期限有副本回归。
- **角色通行券**：原先登录默认把首角色显示为指定角色，且点击指定无响应。只允许当前源明确职业和分支（活动802/2698）；购买/领奖不可自动指定；客户端 C681 主动选择，校验实际角色索引、职业、同账号，附带真实 N2096/N2393 状态与 S681 确认，未绑定明确为 -1，重登保留真实 XP、等级和日/随机周任务及领取状态；重复指定幂等、不同角色拒绝。文件：catalog/character_pass567.go、characters/pass_native_bind567.go、pass_unbound567.go、gamewire/character_pass_bound567.go、channelprobe/pass_native_bind567.go、pass_bound567.go。测试：TestCharacterPassNativeActual567、TestCharacterPassNativeActualProgress567、TestCharacterPassNativeDispatch567。原始指定无响应有协议证据；绑定、100XP、重登专项通过。固定周任务账本保留，尚缺可靠客户端显示字段；活动倒计时额外详情尚未确认。
- **前情回顾**：关闭自动初次进入角色时的故事摘要，不删主线、教程和任务完成记录。文件：characters/selection_state.go、select.go、story_digest_preference567_test.go 等。原生首次入场专项覆盖；仅自动回顾关闭，正常剧情保留。
- **破浪者等未持有辟邪玉角色选角断开**：原来将所有背包的N13视为五字节头；辟邪玉专用空间47原生头只有3字节，零件数也必须发送。现在精确校验3+212×数量，能正确清空前一个角色的辟邪玉界面并进入游戏，不误拒合法空背包。文件：channelprobe/entry_selection_state.go、entry_mature_order567_test.go。TestMatureSelectionEmptyOddInventory567 等专项通过。

## 二、公会、图鉴、材料与装备成长

- **公会硬币**：当前源的有效类型为任务栏而非材料栏。当前源有效槽位为任务栏，按原生栏位正确放置硬币和刷新；同一余额操作不重复。日常奖励已有30,000上限仍保留，不静默扣除超出日常帽的超出日常奖励帽的已有余额。文件：catalog/guild_coin_task567.go，characters/guild_coin_task567.go、quest_stack.go、inventory_place.go、bag_move.go。TestGuildCoinTaskPage567Actual / RealSnapshot。角色余额守恒、实际公会技能使用同一余额。
- **星蕴石图鉴**：普通分解、NPC/副职业/装备库分解以及来源验证的碎片箱，均直接进入角色绑定专用账本，12类套装与通用10415214碎片各自登记；无重复奖励、普通包不占格，数量超限/异常回滚。N2836 原生十三对(ID,count)，通用余额单独呈现，不分摊套装进度。文件：characters/star_shards567.go、primer_craft567.go、disjoint_once.go、booster.go，catalog/primer_disjoint567.go，gamewire/star_shards567.go。测试 TestStarShardRoleMigrationAndOverflow567、TestStarShardDisjointAtomicReceipt567、TestStarShardBooster567；图鉴碎片及通用余额已有客户端反馈/日志确认，提取事务已按配置校验，但缺当前客户端确切领取命令，不冒充完整网络提取。
- **狄瑞吉装备进阶**：C2364/2473 使用正确账号共享材料与普通材料、金币；在同一事务扣除，PVF证明不等价的旧觉醒字段才重置，其他212B状态保持，跨账号/缺料/重放安全。文件：characters/progress_upgrade567.go、catalog/equipment_awaken567.go、channelprobe/equip_ticket.go。TestDiregieActualC2364AllRoles567真实PVF与跨角色专项。
- **星蕴石调适**：C2259 消耗原生账号材料空间44的10415191和金币，按三档165→175→185→195逐级处理，不凭空增加第四档；装备精确N14与同步背包/账号材料/誓约状态。合法新实例状态字段 +C5 按模板/部位/值域原生投影，修复此前调适后进图严格装备校验失败而断线，拒绝其它未知字段。文件：characters/equipment_utility567.go、catalog/sky_feature567.go、catalog/equipment_awaken_wire567.go，gamewire/equipment_detail.go、channelprobe/itemclass.go、equipment_awaken567.go。TestStarAwakenActualAccountInventory567、TestNativeWornAwakening567ActorDetailAndInventory。跨角色/共享余额、终档、重放、装备状态专项通过；恢复真实客户端再验。
- **誓约与星蕴石变换**：C2381 选择源合法套装评级，太初普通誓约不足时使用真实永劫之迷雾规则；被替换普通誓约及星蕴石归还装备库，真实取用同步扣库，虚拟迷雾不制造普通库存。已调适同稀有度优先原槽/跨槽继承，已有目标等级不降级，实际不可继承部分按原生材料规则退款；防止旧调适实体残留被二次退款。精确已提交装备槽 N14 在 S2381 前送出，同时保留全量 refresh，解决旧右栏标题的刷新顺序候选。文件：channelprobe/primer_transform567.go、primer_title_sync567.go、armory.go，characters/primer_transform567.go、catalog/oath_selection.go。TestPrimerTransformActualC2381_567、TestPrimerMistRatingRules567、TestPrimerTuneInheritance567、TestPrimerTitleSyncCommittedRows567。用户实机已确认誓约回库/变换，调适继承及标题刷新另有专项，标题客户端最终复测待确认。
- **纯净的黄金增幅书**：C205 比较原始212B装备状态，不将原有装备元数据归零后误判CAS冲突；真实PVF随机+3至+6，失败不耗书，重放不重复。文件：characters/amplify.go、channelprobe/equip_amplify_567_test.go。实际PVF回归及用户实机确认使用正常。

## 三、道具、消耗品、传送与副本结算

- **批量礼盒**：去掉所有道具统一100的错误限制。以真实当前PVF [mulit open limit]/[disable open at once]、已验证协议及专用箱规则处理；普通可批量箱采用安全分段运算，总持有/消耗/奖池/背包容量同一事务，最终唯一回包，按模板合理聚合展示。保留单开/选择箱/专用前置条件、真实随机抽样和原生专用余额路由，不因分段先扣后失败。文件：catalog/booster_batch567.go、characters/booster_batch567.go、booster.go、sky567.go，gamewire/booster_request.go、channelprobe/booster_batch567.go 等。TestBoosterBatchPlanner567、TestBoosterBatchPermit567、TestBoosterBatchActualSource567；实际675批处理与总量、失败回滚、同会话回执重放专项通过。客户端原生C160一次总数量，避免伪造多次成功；不同合法请求不被永久去重。
- **黑色灾影盒及星蕴石罐**：原错误把NPC购买材料当作开盒第二次费用；现按真实10414462脚本开盒产出，商店购买费用仍保留。C27 真实装备罐10421336按原生池抽取，不能走错误通用盒；保留原生容量及原子扣料。文件：catalog/delezie_material_box567.go、epic_primer_jar567.go、characters 同名及 channelprobe/epic_primer_jar567.go。TestDelezieMaterialBox567Actual、TestDelezieMaterialBoxBatch675567Actual、TestEpicPrimerJar567Actual。
- **快捷栏与有限恢复品**：角色/账号的 C2377 group12/13/26 独立保留、N2822原生恢复，空增量不清空；原有group5不覆盖。C44 普通药物及真实账号金库授权来源精确扣减，原生N14/金库N13刷新，共享冷却、防重放、跨账号拒绝；合法期限 raw+56 保留且不能使用已过期药物。活动/普通/金库同类由当前原生组显示和排序，客户端实际选定的来源才扣，避免盲扣其它药物；活动药优先消耗有实机日志，自动触发本身仍取决于真实客户端命令。文件：channelprobe/quick_auto567.go、vault_recovery567.go、characters/quick_auto567.go、vault_recovery567.go、catalog/vault_recovery567.go、gamewire/quick_auto567.go。TestQuickAutoActualC2377Scopes567、TestFiniteVaultRecoveryActualC44_567、TestGroupedFiniteRecoveryActualScripts567。
- **普通军团/团本奖励**：真实单人正常结算走原子直入背包、共享材料、活动余额或装备/图鉴专用账本，只对实际满包的溢出邮件，原生领取凭证保留且不会重复结算。旧专项判断/周月特殊领奖和征讨未知路径不迁走；白图原直入规则保留。文件：characters/solo_reward_direct567.go、solo_clear.go，channelprobe/solo.go、main.go。TestSoloDirect567、TestSoloDirectOverflow567、军团/solo raid 真实PVF路线专项。非所有奖励统一改为邮件或统一直入。
- **命运抉择挑战后退出**：真实已完成 C2501→C72 返回，先正常ACK并发送正式回城位置/角色重建；仅在已完成的原生路径排除额外S42/重复全量N2/未激活时的重复刷新，真正C35/C2423继续正常处理。活动结算到账与正常回城不混淆。文件：channelprobe/destiny3_exit567.go、main.go。TestDestiny3SettledExitCaptured567、TestCharacterLifeReturnScope。实际挑战奖励有日志，客户端退出闪退是否完全消失待实机。
- **瞬移特效与地图传送**：C2262原生空包应答及N365 action4起飞；仅真实成功 C36 marker5 后N365 action5落地，当前选中且合法装饰皮肤；重复/普通相邻地图/错误角色拒绝，不误触发冷却。文件：channelprobe/town_teleport_visual567.go、main.go。TestTownTeleportNativeVisual567、TestTownTeleportVisualActual567（15合法皮肤及真实保存）。世界地图可能有进一步原生请求，当前未实捕的C462不盲接；不能宣称所有N地图直传完整修好。
- **普通白图异常掉落及翻牌**：当前精确源将内部/测试装备误放入无显式创建权重的普通备用池；现依据有效 grade/rarity、同源item index及完全相同资源路径筛除异常候选。只处理普通随机候选，不删完整装备定义、已获得资产、显式怪物/独立/世界/智能掉落、合法原生旧装备和金币。真实当前来源检查由66,065候选收敛至60,662，不改变各地图原生难度等级。普通玩法及免费翻牌共用同一列表。文件：catalog/ordinary_random_eligibility567.go、gameplay.go。TestOrdinaryRandomEligibility567、TestOrdinaryRandomEligibilityActual567，真实来源白图/翻牌及确定性掉落回归；正式客户端仍应观察具体掉落。

## 四、尚需确认的边界

- 通用普通图、军团、团本与Boss任意血量倍率没有当前客户端可验证的普适实现，本次不计入修复。
- 通行券固定周任务显示、活动倒计时、星蕴石图鉴提取请求、地图N键直选后续请求、命运抉择挑战退出稳定性及誓约右栏标题仍需当前客户端实测，不把离线事务或协议专项当成全量实机验收。
- 本次仅提交游戏功能及通用专项，不包含管理工具增量，不包含游戏本体、原始资源、角色资料、账号、凭据或本机配置。
- 本文件仅为独立接续 PR 的游戏功能修复说明，不取代已经合并的 PR #2。

## 五、此次独立贡献的验证

- 九个相关Go包编译通过，服务端独立构建通过；最终选取70个游戏原生专项顶层测试，全部通过，无失败、无跳过。包含上游重选角色库存刷新回归、通用星蕴碎片变化、真实普通掉落、装备与礼盒事务、当前源协议和回城过程。
- 此处是本次有针对性的回归测试结果，并非全仓库所有测试或全部游戏客户端实机验证。
