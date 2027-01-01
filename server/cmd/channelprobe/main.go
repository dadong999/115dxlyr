package main

import (
	"bytes"
	"context"
	"database/sql"
	"dnflocal/internal/catalog"
	"dnflocal/internal/channel"
	"dnflocal/internal/characters"
	"dnflocal/internal/cnlogin56515"
	"dnflocal/internal/cryptoref"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/pvf"
	"dnflocal/internal/quest"
	"dnflocal/internal/tutorial"
	"dnflocal/internal/world"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Server-wide local item policy. Set once before starting any sessions.
var permanentItems bool

// The client rebuilds these lists even on a same-role re-entry. Keep their
// delivery cache scoped to one selection, not to the lifetime of the socket.
type entryInventorySyncCN struct {
	materialRole  int64
	balances      characters.MaterialBalancesCN
	shardRole     int64
	shards        [12]uint32
	commonShards  uint32
	nextShardPoll time.Time
}

func (s *entryInventorySyncCN) sendMaterials(role int64, balances characters.MaterialBalancesCN, write func(byte, uint16, []byte) error) error {
	if s.materialRole == role && s.balances == balances {
		return nil
	}
	if err := write(0, 13, gamewire.SharedMaterialListCN(balances)); err != nil {
		return err
	}
	s.materialRole, s.balances = role, balances
	return nil
}

// The shard counter is independent of opt-in native materials. Rate limit
// before reading the store, even if the previous read failed.
func (s *entryInventorySyncCN) readShardsDue(now time.Time, force bool) bool {
	if !force && now.Before(s.nextShardPoll) {
		return false
	}
	s.nextShardPoll = now.Add(time.Second)
	return true
}

func (s *entryInventorySyncCN) sendShards(role int64, counts [12]uint32, common uint32, write func(byte, uint16, []byte) error) (bool, error) {
	if s.shardRole == role && s.shards == counts && s.commonShards == common {
		return false, nil
	}
	if err := write(0, 2836, gamewire.StarShardSnapshot567(counts, common)); err != nil {
		return false, err
	}
	s.shardRole, s.shards, s.commonShards = role, counts, common
	return true, nil
}

func main() {
	// The desktop launcher passes all server options as flag/value pairs.
	sortLock567 := flag.String("sort-lock-567", "false", "experimental old C705/C706 sort-lock byte96; default disabled")
	equipmentUtility567 := flag.String("equipment-utility-567", "false", "experimental older C23 coupon repair/C1722 nonfusion inheritance; no current wire capture")
	destiny3Scalar567 := flag.String("native-destiny3-scalar-567", "false", "opt-in server scalar experiment for source-verified III combat/speed blessings; avoid native double application")
	destiny3Life567 := flag.String("native-destiny3-life-567", "false", "opt-in standard C41 handling for III extra event lives, no regular coins")
	legacyConfigMigration := flag.String("migrate-legacy-client-config-cn", "off", "run one-time original settings migration: off, hotkeys, or all (includes display)")
	legacySkillLayoutMigration := flag.Bool("migrate-legacy-skill-layout-cn", false, "run one-time retained old skill slot migration")
	legacyNativeComboMigration := flag.Bool("migrate-legacy-native-combo-cn", false, "run one-time original native preset migration")
	paradoxPreview567 := flag.Bool("paradox-preview-567", false, "enable source-backed paradox town board, discovery and hunts")
	avatarPresetWire567 := flag.Bool("avatar-preset-567", false, "opt-in old source avatar preset wire")
	npcFavorWire567 := flag.Bool("npc-favor-567", false, "opt-in source-backed C806 NPC favor and dye")
	moodWire567 := flag.Bool("mood-567", false, "opt-in native mood selection and account unlock action262")
	renameWire567 := flag.Bool("character-rename-567", false, "opt-in legacy single-ticket C135 town rename")
	titleBookWire567 := flag.Bool("title-book-567", false, "opt-in source-backed title book restore and C404/C405")
	rosterBackgroundWire567 := flag.Bool("roster-background-567", false, "opt-in legacy C1725/N1759 current PVF background selection")
	titleAchievementWire567 := flag.Bool("title-achievement-567", false, "opt-in source-bound legacy C409/N345 title achievement progress")
	aiCompanionWire567 := flag.Bool("ai-companion-wire-567", false, "experimental native APC C1719/C1811 with current-source snapshots")
	nativeTraining567 := flag.String("native-training-567", "false", "enable verified 56.7.15 training maps (client packet acceptance pending)")
	skillCommandDefaults567 := flag.Bool("skill-command-defaults-567", false, "experimental full N19 source default commands with character overrides")
	skillSwitch567 := flag.Bool("skill-switch-567", false, "experimental C1905/N2071 legacy skill switch persistence; requires current client validation")
	nativePet567 := flag.String("native-pet-567", "false", "enable native pet lifecycle, source-verified 56.7.15 (client acceptance pending)")
	keepItems := flag.String("permanent-items", "false", "true ignores item deadlines while preserving effect durations")
	diregieTag567 := flag.Bool("diregie-tag-567", false, "opt-in old C1461 solo tag death wire")
	legacyAppearanceWire567 := flag.Bool("appearance-legacy-wire-567", false, "opt-in old C560 title animation and N343 display effect wire, requires matching client acceptance")
	soleWire567 := flag.Bool("sole-wire-567", false, "opt-in legacy sole equipment request and response; requires client validation")
	blackfangWire567 := flag.Bool("blackfang-567", false, "opt-in exact-current PVF C271 black fang primeval conversion")
	progressWire567 := flag.Bool("progress-upgrade-567", false, "opt-in exact-current PVF Diregie and Michaela upgrade commands")
	progressPVF567 := flag.String("progress-upgrade-pvf", "", "current client Script.pvf verified before opt-in upgrades")
	soleUseVault567 := flag.Bool("sole-use-vault-567", false, "allow bag then personal/shared vault materials and prefer shared gold for opt-in sole commands")
	collectBoxOpt := flag.String("collectbox-compat-567", "false", "opt-in lab compatibility for the selected-box snapshot and 1015-1018 actual-client test")
	buffSwapOpt := flag.String("buff-swap-567", "false", "enable the source-backed 56.7.15 buff switch registration and snapshot")
	accountVaultOpt := flag.String("account-vault-567", "false", "enable source-backed shared vault space 12 for 56.7.15")
	weddingCeremonyOpt := flag.Bool("marriage-ceremony-567", false, "opt-in 567 old ceremony compatibility requiring two real online partners")
	weddingCapsuleOpt := flag.Bool("marriage-capsule-567", false, "opt-in old capsule state; no fabricated gauge")
	weddingVisitOpt := flag.Bool("marriage-partner-visit-567", false, "opt-in old partner visit requiring real online location")
	marriageOpt := flag.String("marriage-567", "false", "enable source-backed local marriage protocol for 56.7.15")
	socialOpt := flag.String("social-567", "false", "enable isolated local human social protocol for 56.7.15")
	knightShieldPhysicalOpt567 := flag.Bool("knight-shield-physical-567", false, "explicit candidate native slot 3/24 and favorites projection")
	knightShieldPath567 := flag.String("knight-shield-preview-567", "", "explicit legacy shield selection preview; not mounted equipment")
	assaultPreviewPath567 := flag.String("assault-selection-preview-567", "", "explicit current Harlem Assault gate and selection preview; no dungeon charges")
	skyPath567 := flag.String("sky-exploration-567", "", "explicit preview of legacy exploration wire on current source")
	eventExchangePath := flag.String("event-exchange-567", "", "explicit actual 56.7.15 Destiny III and Primeval exchange catalog")
	sharedMaterialOpt := flag.String("shared-material-567", "false", "enable source-backed native shared material space36, persists on migrated account")
	explorerWalletOpt := flag.String("explorer-wallet-567", "false", "restore old explorer wallets without enabling unverified purchase protocol")
	weiyangSelectOpt := flag.String("weiyang-select-567", "false", "opt-in old Weiyang selector only; no unverified dungeon entry")
	workshopEmblemDisjoint := flag.Bool("workshop-emblem-disjoint-567", false, "opt-in unverified 56.7.15 old C2408 compatibility")
	workshopEmblemUpgrade := flag.Bool("workshop-emblem-upgrade-567", false, "opt-in unverified 56.7.15 old C2409 compatibility")
	workshopAvatarDye := flag.Bool("workshop-avatar-dye-567", false, "opt-in unverified 56.7.15 old C490 compatibility")
	workshopAvatarDisjoint := flag.Bool("workshop-avatar-disjoint-567", false, "opt-in unverified 56.7.15 old C202 compatibility")
	workshopAvatarRecast := flag.Bool("workshop-avatar-recast-567", false, "opt-in unverified 56.7.15 old C795 compatibility")
	workshopAvatarConvert := flag.Bool("workshop-avatar-convert-567", false, "opt-in unverified 56.7.15 old C507 action66 compatibility")
	cubeOpt := flag.String("cube-contract-567", "false", "enable source-backed cube selection / skill material compatibility")
	cfg := flag.String("config", "configs/channel.json", "source-derived local directory")
	directoryFixtures := flag.String("directory-fixtures", "", "optional folder containing directory.bin for msg18 only")
	directoryGID := flag.Uint64("directory-gid", 0, "fixture group to advertise (0: all groups)")
	scriptFixture := flag.String("script-fixture", "", "optional raw script.bin for msg10")
	channelPortBase := flag.Int("channel-port-base", 0, "experimental: give each directory record its own loopback game port starting at this base (0 = off)")
	localRaids := flag.String("local-raids", "false", "publish supported local raid lobbies using the active channel script (true or false)")
	activityPath := flag.String("local-activities", "", "local CN 56.5.15 activity catalog, empty disables the calendar")
	events567Path := flag.String("events-567", "", "56.7.15 DNF18 content overlay for a separate CN test database")
	nativeAbyss567 := flag.String("native-abyss-567", "false", "enable verified 56.7.15 reward tables and experimental nonzero omen notices (true/false)")
	nativeWorldBoss567 := flag.String("native-worldboss-567", "false", "enable experimental exact 56.7.15 world boss channel (true/false)")
	asrahanPreObserve567 := flag.Bool("asrahan-pre-observe-567", false, "observe actual type92 recruitment lobby only; no battle/rewards")
	nativeNightmare567 := flag.String("native-nightmare-567", "false", "enable 56.7.15 experimental N2399 exact nightmare fame keys (true/false)")
	nightmareLocalFameDir567 := flag.String("nightmare-local-fame-567", "", "opt-in local top-3% monthly fame snapshot directory; not official CN population")
	out := flag.String("out", "../runtime/channel01", "probe evidence directory")
	seconds := flag.Int("seconds", 240, "bounded lifetime")
	entryGap := flag.Int("entry-gap-ms", 0, "diagnostic spacing between entry packets")
	entryLimit := flag.Int("entry-limit", 0, "diagnostic: send only first N entry-plan packets, 0 sends all")
	explorerPurchasePreview567 := flag.Bool("explorer-purchase-preview-567", false, "enable C1406 explorer purchases for local client acceptance")
	explorerRosterPreview567 := flag.Bool("explorer-roster-preview-567", false, "enable C1468-C1470 explorer roster actions for local client acceptance")
	adventureQueryOption567 := flag.String("adventure-query-preview-567", "false", "enable native 56.7 adventure overview and season claims (true/false)")
	guildStatsPreviewFlag := flag.Bool("guild-stats-preview", false, "experimental 567 guild base-stat projection; panel acceptance required")
	guildProgressPreviewFlag := flag.Bool("guild-progression-preview", false, "experimental source-backed guild progression on disposable save only")
	guildMembershipPreviewFlag := flag.Bool("guild-membership-preview", false, "experimental single-client 567 guild mutations; copied disposable save only")
	guildReadonlyPreview := flag.Bool("guild-readonly-preview", false, "experimental 56.7.15 guild query only (C67/C1499); requires a copied test save")
	oathReinforcePath := flag.String("oath-reinforce-567-cache", "", "actual 567 oath reinforcement source")
	oathReinforceWire := flag.String("oath-reinforce-wire-567", "false", "opt-in legacy C2417/C2418 and reinforcement projection")
	legacy83_95Path567 := flag.String("legacy-83-95-cache", "", "verified current Total War and Borderline source")
	legacy83_95Observe567 := flag.Bool("legacy-83-95-observe", false, "only observe real type83 and 95 lobbies; not battle")
	engravedPath567 := flag.String("engraved-567-cache", "", "current 2026 engraved nightmare rules for reward and safe observation")
	auctionRoomSource567 := flag.String("auction-room-observe-567", "", "exact current source for non-battle auction room observation only")
	engravedObserve567 := flag.Bool("engraved-observe-567", false, "observe current type127 only if authentic directory row exists")
	lateStoryPath := flag.String("late-story-567-cache", "", "opt-in exact 2026 epilogue and silent truth scene resource")
	storySceneFlag := flag.String("early-story-scene-567", "false", "opt-in native 21029 cinematic replay")
	skipAreaBinding := flag.Bool("skip-area-binding", false, "diagnostic: omit old NOTI24 area_actor_binding entry packet")
	dbPath := flag.String("database", "../data/characters.sqlite", "persistent local character database")
	policyPath := flag.String("character-policy", "configs/characters.json", "local initial character policy")
	starterPath := flag.String("starter-catalog", "../data/catalog/starter.json", "current PVF initial attributes and skills")
	sourceChecksum := flag.String("source-pvf-sha256", "1efd0c5a1d8250656f66a874069387218766104cad515efaf1751bf3ebdc9e07", "expected decoded PVF hash; all catalogs must match")
	clientBuild := flag.String("client-build", "55.9.19.0", "exact protocol build")
	weaponImprintOption := flag.String("weapon-imprint-567", weaponImprintDefault567, "explicit opt-in to old C2077 weapon imprint candidate (true or false)")
	weaponSkinOption := flag.String("weapon-skin-567", weaponSkinDefault567, "explicit opt-in to candidate 56.7.15 weapon skin snapshots/selections (true or false)")
	weaponSkinAliasManifest := flag.String("weapon-skin-alias-manifest", "", "verified appearance-only weapon avatar alias manifest")
	weaponSkinAliasManifestHash := flag.String("weapon-skin-alias-manifest-sha256", "", "expected SHA-256 of approved weapon avatar alias manifest")

	weaponSkinAliasClientPVF := flag.String("weapon-skin-alias-client-pvf", "", "actual patched client Script.pvf to hash against manifest")
	legacyCera := flag.String("legacy-role-cera", "false", "true preserves existing role wallets until explicit account migration")
	dungeonPath := flag.String("tutorial-dungeons", "../data/catalog/tutorial-dungeons.json", "current PVF tutorial rooms")
	hotbarPath := flag.String("initial-hotbar", "configs/initial-hotbar.json", "official-reference initial hotbar")
	gameplayPath := flag.String("gameplay-catalog", "../data/catalog/gameplay.json", "current PVF monster and item rules")
	pvfPath := flag.String("pvf-path", "", "optional source PVF for runtime 56.5 catalogs (etc/amplifyitem.etc, etc/upgrade.etc, etc/amplifyupgrade.etc)")
	scriptCache := flag.String("script-cache", "", "read-only merged SQLite script source, mutually exclusive with -pvf-path")
	destiny3Cache := flag.String("destiny3-town", "", "matching CN Destiny III NPC and town catalog, replaces legacy event 4171")
	proficiencyOption := flag.String("proficiency-567", proficiencyDefault567, "explicit opt-in to 56.7.15 proficiency candidate (true or false)")
	randomOptionPath := flag.String("random-option-catalog", "../data/catalog/random-options.json", "current PVF random-option rules")
	worldPath := flag.String("world-catalog", "../data/catalog/world.json", "current PVF town portals")
	questPath := flag.String("quest-catalog", "../data/catalog/quests.json", "current PVF quests")
	questDungeonPath := flag.String("quest-dungeons", "../data/catalog/quest-dungeons.json", "current PVF initial story mazes")
	odysseyPath := flag.String("odyssey-catalog", "../data/catalog/odyssey.json", "current PVF Arad Odyssey rules")
	odysseyDungeonPath := flag.String("odyssey-dungeons", "../data/catalog/odyssey-dungeons.json", "current PVF Arad Odyssey mazes")
	adventurePath := flag.String("adventure-catalog", "../data/catalog/adventure-collection.json", "current PVF adventure collection groups")
	shopPath := flag.String("shop-catalog", "../data/catalog/shops.json", "current PVF NPC shops")
	walletPath := flag.String("local-wallet", "configs/local-wallet.json", "local cera/point balances (no payment channel locally)")
	ceraShopPath := flag.String("cerashop-catalog", "../data/catalog/cerashop.json", "current PVF cera shop catalog, or off for a local test without the shop")
	fatiguePotionPath := flag.String("fatigue-potions", "", "optional exact55 source fatigue potion catalog")
	boxPath := flag.String("box-catalog", "", "optional source-backed weighted box catalog")
	avatarBoxPath := flag.String("avatar-box-catalog", "", "source whole-category avatar selections")
	expertPath := flag.String("expert-catalog", "", "exact PVF expert profession initialization")
	expertEnchant567Flag := flag.String("expert-enchant-567", "false", "opt-in 56.7.15 personal enchant wire (true or false)")
	expertMachine567Flag := flag.String("expert-machine-567", "false", "opt-in 56.7.15 disassembler maintenance wire (true or false)")
	expertDisjoint567Flag := flag.String("expert-disjoint-567", "false", "opt-in 56.7.15 personal disassembler wire (true or false)")
	itemNamesPath := flag.String("item-name-index", "", "optional read-only PVF item names for actionable refusals")
	channelAddr := flag.String("channel-addr", "127.0.0.1:0", "directory listener address (pin it to re-bind the same port across restarts)")
	gameAddr := flag.String("game-addr", "127.0.0.2:0", "game listener address (pin it to re-bind the same port across restarts)")
	nativeArbitrator := flag.String("native-arbitrator-567", "false", "opt-in source-bound 56.7.15 Arbitrator")
	nativeEmber := flag.String("native-ember-567", "false", "opt-in: sourced native Ember solo sector (unaccepted by live client)")
	emberSourceDir := flag.String("ember-source-dir", "", "local generated, hash-verified Ember source files")
	nativeDream := flag.String("native-dreamtower-567", "false", "opt-in native Dream Tower (client acceptance pending)")
	dreamSourceDir := flag.String("dream-source-dir", "", "local verified Dream Tower source")
	flag.Parse()
	if *adventureQueryOption567 != "true" && *adventureQueryOption567 != "false" {
		panic("adventure-query-preview-567 must be true or false")
	}
	adventureQueryEnabled567 := *adventureQueryOption567 == "true"
	if flag.NArg() != 0 {
		panic(fmt.Sprintf("unexpected positional arguments: %q; use -boolean-flag=true", flag.Args()))
	}
	if *nativeDream != "false" && (*nativeDream != "true" || *localRaids != "true") {
		panic("native Dream requires explicit true/false and local raids")
	}
	if *nativeEmber != "false" && (*nativeEmber != "true" || *localRaids != "true") {
		panic("native Ember requires explicit true/false and local raids")
	}
	if *sortLock567 != "false" && *sortLock567 != "true" {
		panic("invalid sort lock flag")
	}
	if *equipmentUtility567 != "false" && *equipmentUtility567 != "true" {
		panic("invalid equipment utility flag")
	}

	if *nativePet567 != "true" && *nativePet567 != "false" {
		panic("expected -native-pet-567 true or false")
	}
	if *nativePet567 == "true" && (*clientBuild != "56.7.15.0" || *scriptCache == "" && *pvfPath == "") {
		panic("native pet lifecycle requires exact 56.7.15 source")
	}
	if *nativeTraining567 != "true" && *nativeTraining567 != "false" {
		panic("expected -native-training-567 true or false")
	}
	if *nativeTraining567 == "true" && *pvfPath == "" && *scriptCache == "" {
		panic("native training requires exact script source")
	}
	if (*destiny3Scalar567 != "true" && *destiny3Scalar567 != "false") || (*destiny3Life567 != "true" && *destiny3Life567 != "false") {
		panic("expected native destiny3 flags true or false")
	}
	if (*destiny3Scalar567 == "true" || *destiny3Life567 == "true") && *clientBuild != "56.7.15.0" {
		panic("native destiny III effects require 56.7.15")
	}
	if *keepItems != "true" && *keepItems != "false" {
		panic("expected -permanent-items true or false")
	}
	permanentItems = *keepItems == "true"
	if *collectBoxOpt != "true" && *collectBoxOpt != "false" {
		panic("expected -collectbox-compat-567 true or false")
	}
	// 56.7 has its own login contract. The catalog overlay can also run
	// with the original V5 client for offline compatibility checks.
	login567 := *clientBuild == "56.7.15.0"
	if *nativeNightmare567 != "true" && *nativeNightmare567 != "false" {
		panic("native-nightmare-567 must be true or false")
	}
	if *nativeNightmare567 == "true" && !login567 {
		panic("native nightmare fame requires 56.7.15 client")
	}
	for _, v := range []string{*expertEnchant567Flag, *expertMachine567Flag, *expertDisjoint567Flag} {
		if v != "true" && v != "false" {
			panic("expert opt-in flags expect true or false")
		}
		if v == "true" && !login567 {
			panic("expert 567 opt-in requires exact 56.7.15.0")
		}
	}
	expertEnchant567Enabled := login567 && *expertEnchant567Flag == "true"
	expertMachine567Enabled := login567 && *expertMachine567Flag == "true"
	expertDisjoint567Enabled := login567 && *expertDisjoint567Flag == "true"
	if *nativeWorldBoss567 != "true" && *nativeWorldBoss567 != "false" {
		panic("native-worldboss-567 must be true or false")
	}
	if *nativeWorldBoss567 == "true" && !login567 {
		panic("world boss requires exact 56.7.15 client")
	}
	if *nativeAbyss567 != "true" && *nativeAbyss567 != "false" {
		panic("native-abyss-567 must be true or false")
	}
	if *nativeAbyss567 == "true" && !login567 {
		panic("native-abyss-567 requires client build 56.7.15.0")
	}
	if *collectBoxOpt == "true" && (!login567 || !permanentItems) {
		panic("collectbox compatibility requires CN 56.7.15 and permanent item policy")
	}
	cn56 := *clientBuild == "56.0.21.0" || login567
	if *nativeArbitrator != "false" && (*nativeArbitrator != "true" || !login567 || !permanentItems || *scriptCache == "") {
		panic("native Arbitrator requires 56.7.15 permanent script cache")
	}
	newLoginSession := cnlogin56515.NewOfficialSession
	encodeRoster := characters.ListWithChannelUnlocks
	firstGate := uint16(cnlogin56515.CommandGate2496)
	if login567 {
		newLoginSession = cnlogin56515.NewOfficialSession567
		encodeRoster = characters.ListWithChannelUnlocks567
		firstGate = cnlogin56515.CommandGate2497
	}
	cn567 := *events567Path != ""
	if login567 && !cn567 {
		panic("56.7.15 login requires the matching -events-567 catalog")
	}
	if cn567 && (!cn56 || *activityPath == "" || (*destiny3Cache != "" && !login567) || *avatarBoxPath == "" || !permanentItems) {
		panic("56.7.15 requires the CN V5 baseline, local activities, permanent avatars and matching Destiny client")
	}
	if *pvfPath != "" && *scriptCache != "" {
		panic("choose one of -pvf-path or -script-cache")
	}
	preloginID, profileErr := preloginCommand(*clientBuild)
	if profileErr != nil {
		panic(profileErr)
	}
	if *entryGap < 0 || *entryGap > 1000 {
		panic("invalid diagnostic entry gap")
	}
	c, e := channel.Load(*cfg)
	if e != nil {
		panic(e)
	}
	dirConfig := c
	if *directoryFixtures != "" || *directoryGID != 0 || *scriptFixture != "" {
		if *scriptFixture != "" {
			dirConfig, e = dirConfig.WithScriptFixture(*scriptFixture)
			if e != nil {
				panic(e)
			}
		}
	}
	if *directoryFixtures != "" || *directoryGID != 0 {
		dirConfig, e = dirConfig.WithDirectoryFixtures(*directoryFixtures, *directoryGID)
		if e != nil {
			panic(e)
		}
	}
	if *channelPortBase != 0 && *channelPortBase < 1024 {
		panic("channel-port-base must be >= 1024")
	}
	if *localRaids != "false" && (*localRaids != "true" || *channelPortBase == 0 || *scriptFixture == "") {
		panic("expected -local-raids false, or true with a script fixture and channel-port-base")
	}
	if *seconds < 0 || *seconds > 900 {
		panic("invalid duration")
	}
	if e = os.MkdirAll(*out, 0755); e != nil {
		panic(e)
	}
	policy, e := characters.LoadPolicy(*policyPath)
	if e != nil {
		panic(e)
	}
	store, e := characters.Open(*dbPath, policy)
	if e != nil {
		panic(e)
	}
	defer store.Close()
	if login567 && cn567 {
		store.EnableBlackDiamond567()
		store.EnableSkillEnhancement567()
	}
	starter, e := catalog.LoadStarter(*starterPath, *sourceChecksum)
	if e != nil {
		panic(e)
	}
	var refundedBacksteps int64
	if login567 {
		starter, e = starter.WithSkillRules567()
		if e != nil {
			panic(e)
		}
	}
	if login567 && *skillCommandDefaults567 {
		starter, e = starter.WithSkillCommandDefaults567()
		if e != nil {
			panic(e)
		}
	}
	dungeons, e := catalog.LoadDungeons(*dungeonPath, starter.Source.Checksum)
	if e != nil {
		panic(e)
	}
	hotbar, e := catalog.LoadHotbar(*hotbarPath, starter.Source.Checksum)
	if e != nil {
		panic(e)
	}
	gameplay, e := catalog.LoadGameplay(*gameplayPath, starter.Source.Checksum)
	if e != nil {
		panic(e)
	}
	if permanentItems != gameplay.Source.PermanentItems || permanentItems && len(gameplay.TimedItems) == 0 {
		panic("item lifetime policy mismatch: rebuild catalogs with matching -permanent-items")
	}
	gamewire.SetPermanentItems(permanentItems, gameplay.TimedItems)
	if *legacyConfigMigration != "off" {
		if !login567 || (*legacyConfigMigration != "hotkeys" && *legacyConfigMigration != "all") {
			panic("legacy client settings migration requires 56.7.15 and hotkeys/all mode")
		}
		report, err := store.MigrateLegacyPreferencesCN(context.Background(), *legacyConfigMigration == "all")
		if err != nil {
			panic(fmt.Sprintf("legacy client config migration: %v", err))
		}
		fmt.Printf("legacy client config migration: hotkey groups=%d display keys=%d\n", report.HotkeyGroups, report.DisplayKeys)
	}
	if *legacySkillLayoutMigration {
		if !login567 {
			panic("legacy skill layout migration requires 56.7.15")
		}
		count, err := migrateLegacySkillLayoutsCN(store, starter, gameplay, hotbar)
		if err != nil {
			panic(fmt.Sprintf("legacy skill layout migration: %v", err))
		}
		fmt.Printf("legacy skill layout migration: %d imported\n", count)
	}
	if *legacyNativeComboMigration {
		if !login567 {
			panic("legacy native combo migration requires 56.7.15")
		}
		count, err := migrateLegacyNativeCombosCN(store, starter, gameplay, hotbar)
		if err != nil {
			panic(fmt.Sprintf("legacy native combo migration: %v", err))
		}
		fmt.Printf("legacy native combo migration: %d imported\n", count)
	}

	var amplification *catalog.Amplification
	var upgradeTickets *catalog.UpgradeTicketCatalog
	var equipmentUpgrade *catalog.EquipmentUpgradeCatalog
	var forgeCatalog *catalog.ForgeCatalog
	var pvfEquipment *catalog.PVFEquipmentLookup
	var inheritance567 catalog.Inheritance567
	var awakening567 catalog.EquipmentAwaken567
	var blackfangRules567 blackfangCatalog567
	var progressRules567 progressCatalog567
	var soleRules567 map[uint32]characters.SoleRule567
	var armory *armoryCatalog
	var disjointRules *catalog.CNDisjoint
	var oathRules *catalog.OathSelections
	var oathReinforceRules *catalog.OathReinforceRules567
	var oathSeason catalog.OathSeason567
	var oathClearRules catalog.OathClearRules567
	var oathClaims *catalog.OathClaims567
	var pvfArchive *pvf.Archive
	var arb567 *catalog.Arbitrator567
	var training567 map[uint32]catalog.Dungeon
	var synopsisCatalog catalog.SynopsisCatalog
	var channelTownTable *world.ChannelTownTable
	if *pvfPath != "" || *scriptCache != "" {
		var archive *pvf.Archive
		var loadErr error
		if *scriptCache != "" {
			archive, loadErr = pvf.OpenScriptCache(*scriptCache)
		} else {
			archive, loadErr = pvf.LoadArchive(pvf.Options{Path: *pvfPath, MaxBytes: 2 << 30})
		}
		if loadErr != nil {
			panic(fmt.Sprintf("load gameplay source: %v", loadErr))
		}
		defer archive.Close()
		archive.SetPermanentItems(permanentItems)
		if archive.Snapshot().Checksum != starter.Source.Checksum {
			panic(fmt.Sprintf("amplification PVF checksum %s does not match starter %s", archive.Snapshot().Checksum, starter.Source.Checksum))
		}
		pvfArchive = archive
		if *nativeArbitrator == "true" {
			arb567, e = catalog.ImportArbitrator567(archive)
			if e != nil {
				panic(e)
			}
		}
		if login567 && *equipmentUtility567 == "true" {
			inheritance567, loadErr = catalog.ImportInheritance567(archive)
			if loadErr != nil {
				panic(fmt.Sprintf("equipment inheritance source: %v", loadErr))
			}
		}
		if login567 {
			initWeiyangCatalog(archive, *scriptCache)
			if weiyangItemsDB != nil {
				defer weiyangItemsDB.Close()
			}
			awakening567, loadErr = catalog.LoadEquipmentAwaken567()
			if loadErr != nil {
				panic(fmt.Sprintf("equipment awakening source: %v", loadErr))
			}

		}
		if *nativePet567 == "true" {
			if err := characters.EnablePet567(archive.Snapshot().Checksum); err != nil {
				panic(err)
			}
		}
		if *nativeTraining567 == "true" {
			if !login567 {
				panic("native training requires client 56.7.15")
			}
			training567, loadErr = catalog.ImportTraining567(archive)
			if loadErr != nil {
				panic(loadErr)
			}
		}
		loaded, ampErr := catalog.ImportAmplification(archive)
		if ampErr != nil {
			panic(fmt.Sprintf("import amplification catalog: %v", ampErr))
		}
		amplification = &loaded
		tickets, ticketErr := catalog.ImportUpgradeTicketCatalog(archive)
		if ticketErr != nil {
			panic(fmt.Sprintf("import upgrade ticket catalog: %v", ticketErr))
		}
		upgradeTickets = tickets
		upgradeCatalog, upgradeErr := catalog.ImportEquipmentUpgradeCatalog(archive, tickets)
		if upgradeErr != nil {
			panic(fmt.Sprintf("import equipment upgrade catalog: %v", upgradeErr))
		}
		equipmentUpgrade = upgradeCatalog
		forged, forgeErr := catalog.ImportForgeCatalog(archive)
		if forgeErr != nil {
			panic(fmt.Sprintf("import forge catalog: %v", forgeErr))
		}
		forgeCatalog = forged
		equipmentLookup, lookupErr := catalog.NewPVFEquipmentLookup(archive)
		if lookupErr != nil {
			panic(fmt.Sprintf("import PVF equipment lookup: %v", lookupErr))
		}
		pvfEquipment = equipmentLookup
		if login567 && *blackfangWire567 {
			blackfangRules567, loadErr = loadBlackfang567()
			if loadErr != nil {
				panic(loadErr)
			}
			if e := verifyProgressPVF567(*progressPVF567, blackfangRules567.PVF); e != nil {
				panic(e)
			}
		}
		if login567 && *progressWire567 {
			progressRules567, loadErr = loadProgress567(archive.Snapshot().Checksum)
			if loadErr != nil {
				panic(loadErr)
			}
			if e := verifyProgressPVF567(*progressPVF567, progressRules567.ClientPVF); e != nil {
				panic(e)
			}
		}
		if login567 {
			soleRules567, loadErr = loadSole567(archive, pvfEquipment)
			if loadErr != nil && *soleWire567 {
				panic(loadErr)
			}
			soleFameRules567 = soleRules567
		}
		if login567 {
			if err := installOathFame567(archive, gameplay, pvfEquipment); err != nil {
				panic(fmt.Sprintf("load 56.7 oath fame: %v", err))
			}
		}
		if cn56 {
			if err := configureCreatureGrowth(store, archive); err != nil {
				fmt.Fprintf(os.Stderr, "CN creature experience unavailable: %v\n", err)
			}
		}
		if *scriptCache != "" && cn56 {
			armory, loadErr = loadArmoryCatalog(archive, pvfEquipment)
			if loadErr != nil {
				panic(fmt.Sprintf("load CN armory: %v", loadErr))
			}
			disjointRules, loadErr = catalog.NewCNDisjoint(archive)
			if loadErr != nil {
				panic(fmt.Sprintf("load CN disjoint: %v", loadErr))
			}
			if login567 {
				oathSeason, loadErr = catalog.LoadOathSeason567(archive)
				if loadErr != nil {
					panic(fmt.Sprintf("load CN oath season: %v", loadErr))
				}
				if adventureQueryEnabled567 {
					oathClearRules, loadErr = catalog.LoadOathClearRules567(archive)
					if loadErr != nil {
						panic(fmt.Sprintf("load CN oath clear rules: %v", loadErr))
					}
					claims, claimErr := catalog.LoadOathClaims567(archive)
					if claimErr != nil {
						panic(fmt.Sprintf("load CN oath claims: %v", claimErr))
					}
					oathClaims = &claims
				}
			}
			oathRules, loadErr = pvfEquipment.OathSelections()
			if loadErr != nil {
				fmt.Fprintf(os.Stderr, "CN oath selection unavailable: %v\n", loadErr)
			}
		}
		synopses, synopsisErr := catalog.ImportSynopsisCatalog(archive)
		if synopsisErr != nil {
			panic(fmt.Sprintf("import PVF synopsis catalog: %v", synopsisErr))
		}
		synopsisCatalog = synopses
	}
	if e = store.OpenGameplay(context.Background()); e != nil {
		panic(e)
	}
	if *nativePet567 == "true" {
		if e = store.RestorePet567(context.Background()); e != nil {
			panic(e)
		}
	}
	// Packet previews run inside the single-connection inventory transaction.
	// Never query the Store from a fame projection callback.
	var symbolFameCache567, oathFameCache567 sync.Map
	if login567 {
		if err := store.OpenOdyssey567(context.Background()); err != nil {
			panic(err)
		}
		if err := store.OpenLearnedSkills(context.Background()); err != nil {
			panic(err)
		}
		refundedBacksteps, e = store.ReconcileBackstep567(context.Background(), starter)
		if e != nil {
			panic(e)
		}
		if err := store.OpenEmblems567(context.Background()); err != nil {
			panic(err)
		}
		if err := store.RestoreSymbols567(context.Background()); err != nil {
			panic(err)
		}
		symbolFameByRole567 = func(id int64) uint32 {
			v, _ := symbolFameCache567.Load(id)
			fame, _ := v.(uint32)
			return fame
		}
	}
	if e = store.OpenQuestsAndWallets(context.Background()); e != nil {
		panic(e)
	}
	if e = store.OpenInventoryUpgrade(context.Background()); e != nil {
		panic(e)
	}
	if e = store.OpenSelectionState(context.Background()); e != nil {
		panic(e)
	}
	if e = store.OpenUpgradePotionState(context.Background()); e != nil {
		panic(e)
	}
	var fatiguePotions catalog.FatiguePotions
	if *fatiguePotionPath != "" {
		if *clientBuild != "55.9.19.0" {
			panic("fatigue potion protocol only validated for55")
		}
		fatiguePotions, e = catalog.LoadFatiguePotions(*fatiguePotionPath, starter.Source.Checksum)
		if e != nil {
			panic(e)
		}
		if e = store.OpenFatiguePotions(context.Background()); e != nil {
			panic(e)
		}
	}
	if *legacyCera != "true" && *legacyCera != "false" {
		panic("invalid legacy-role-cera mode")
	}
	if *legacyCera == "true" {
		e = store.EnableLegacyCera(context.Background())
	} else {
		e = store.ValidateAccountCeraMigration(context.Background())
	}
	if e != nil {
		panic(e)
	}
	if *clientBuild == "55.9.19.0" || cn56 {
		if e = store.OpenMail(context.Background()); e != nil {
			panic(e)
		}
	}
	randomOptions, e := catalog.LoadRandomOptions(*randomOptionPath, starter.Source.Checksum)
	if e != nil {
		panic(e)
	}
	wc, e := catalog.LoadWorld(*worldPath)
	if e != nil {
		panic(e)
	}
	if pvfArchive != nil {
		table, tableErr := world.LoadChannelTownTable(pvfArchive, &wc)
		if tableErr != nil {
			panic(fmt.Sprintf("load channel town table: %v", tableErr))
		}
		channelTownTable = table
	}
	qc, e := catalog.LoadQuests(*questPath)
	if e != nil {
		panic(e)
	}
	var npcFavorRules catalog.NPCFavorRules567
	if login567 && *npcFavorWire567 {
		npcFavorRules, e = catalog.ImportNPCFavor567(pvfArchive)
		if e != nil {
			panic(e)
		}
	}
	var moodRules catalog.MoodRules567
	if login567 && *moodWire567 {
		moodRules, e = catalog.ImportMood567(pvfArchive)
		if e != nil {
			panic(e)
		}
	}
	var titleBookRules catalog.TitleBookRules567
	if login567 && *titleBookWire567 {
		titleBookRules, e = catalog.ImportTitleBook567(pvfArchive)
		if e != nil {
			panic(e)
		}
	}
	var rosterBackgroundRules catalog.RosterBackgroundRules567
	if login567 && *rosterBackgroundWire567 {
		rosterBackgroundRules, e = catalog.ImportRosterBackground567(pvfArchive)
		if e != nil {
			panic(e)
		}
	}
	var titleAchievementRules catalog.TitleAchievementRules567
	if login567 && *titleAchievementWire567 {
		titleAchievementRules, e = catalog.BuildTitleAchievementRules567(qc, starter.Source.Checksum)
		if e != nil {
			panic(e)
		}
	}
	var road *catalog.PrimevalRoad
	var activities *localActivities
	var events567 *pvf.Archive
	var ascensionScene *catalog.Dungeon
	var story21029Scene *catalog.Dungeon
	if *storySceneFlag != "false" && *storySceneFlag != "true" {
		panic("invalid early-story-scene-567 flag")
	}
	if *storySceneFlag == "true" {
		if !login567 || pvfArchive == nil {
			panic("early story scene requires exact 56.7.15 catalog")
		}
		story21029Scene, e = catalog.InstallStory21029(pvfArchive, &qc)
		if e != nil {
			panic(e)
		}
	}
	if cn567 {
		events567, e = pvf.OpenScriptCache(*events567Path)
		if e != nil {
			panic(e)
		}
		if events567.Snapshot().Checksum != activitySource567 {
			panic("wrong DNF18 event export, expected 56.7.15")
		}
		events567.SetPermanentItems(true)
	}
	if cn56 && *scriptCache != "" {
		eventPath := filepath.Join(filepath.Dir(*scriptCache), "primeval-56515.db")
		if _, statErr := os.Stat(eventPath); os.IsNotExist(statErr) {
			// Legacy development snapshots used the full event export.
			eventPath = filepath.Join(filepath.Dir(*scriptCache), "events-56515.db")
		}
		if _, statErr := os.Stat(eventPath); statErr == nil {
			events, err := pvf.OpenScriptCache(eventPath)
			if err != nil {
				panic(fmt.Errorf("open CN events: %w", err))
			}
			events.SetPermanentItems(permanentItems)
			if filepath.Base(eventPath) == "primeval-56515.db" {
				if _, ok := events.FindFile("etc/freepassitem.etc"); !ok || events.Snapshot().Checksum != "66f661147650a090bf95deda75d90d207e8eb268f2f045809e74ec85b6c62d7c" {
					panic("primeval road requires 56.5.15 event and freepass data")
				}
			}
			road, err = loadRoadBattle(events, &gameplay)
			if err != nil {
				panic(fmt.Errorf("load primeval road battle: %w", err))
			}
			if *activityPath != "" {
				if err = catalog.BindRoadSearchUpgrades(road, amplification, upgradeTickets); err != nil {
					panic(err)
				}
				if err = store.EnableRoadSearch(road); err != nil {
					panic(err)
				}
			}
			if err = installRoadTown(events, &wc, &qc); err != nil {
				panic(fmt.Errorf("load primeval road town: %w", err))
			}
			if cn567 {
				if err = catalog.ApplyQuests567(&qc, events567); err != nil {
					panic(err)
				}
				if err = catalog.InstallAscension567(events567, &wc, &qc, &gameplay); err != nil {
					panic(fmt.Errorf("load ascension town: %w", err))
				}
				if ascensionScene, err = catalog.LoadAscensionScene567(events567); err != nil {
					panic(err)
				}
				if err = store.EnableAscension567Quests(&qc); err != nil {
					panic(err)
				}
			}
			if err = store.EnablePrimevalRoadQuests(&qc); err != nil {
				panic(err)
			}
			gamewire.SetPermanentItems(permanentItems, gameplay.TimedItems)
			if err := events.Close(); err != nil {
				panic(err)
			}
		} else if !os.IsNotExist(statErr) {
			panic(statErr)
		}
	}
	if *activityPath != "" {
		if !cn56 || !permanentItems || armory == nil || road == nil || *scriptCache == "" {
			panic("local activities require permanent CN V5 and 56.5.15 primeval data")
		}
		activityCache, err := pvf.OpenScriptCache(*activityPath)
		if err != nil {
			panic(err)
		}
		activityCache.SetPermanentItems(true)
		activities, err = localActivityCalendar(pvfArchive, activityCache)
		if err != nil {
			panic(err)
		}
		if activities.attendance, err = loadLocalAttendance(*scriptCache); err != nil {
			panic(err)
		}
		if activities.attendance.Band == nil {
			panic("missing band board")
		}
		if activities.boxes, err = catalog.BindLocalActivityItems(activityCache, &gameplay, upgradeTickets, pvfEquipment); err != nil {
			panic(err)
		}
		if err = activities.miracle.BindBoxes(activities.boxes); err != nil {
			panic(err)
		}
		if err = activityCache.Close(); err != nil {
			panic(err)
		}
		if cn567 {
			if err = activities.install567(events567, &gameplay, upgradeTickets); err != nil {
				panic(err)
			}
		}
		armory.eventDiscount = true
		gamewire.SetPermanentItems(permanentItems, gameplay.TimedItems)
	}
	destiny3Enabled := *destiny3Cache != ""
	var destiny3Dungeon catalog.Dungeon
	var destiny3Config *destiny3Rules
	if destiny3Enabled {
		if !cn56 || *scriptCache == "" {
			panic("destiny III town requires the CN script catalog")
		}
		if err := installDestiny3Town(*destiny3Cache, &wc, &qc, store, &destiny3Dungeon, cn567); err != nil {
			panic(fmt.Errorf("install destiny III town: %w", err))
		}
		if login567 {
			var rulesErr error
			destiny3Config, rulesErr = loadDestiny3Rules(*destiny3Cache, qc.Source.Checksum, &gameplay, permanentItems)
			if rulesErr != nil {
				panic(fmt.Errorf("load destiny III progression: %w", rulesErr))
			}
			if cn567 && activities != nil {
				if err := activities.installTrialMissions567(filepath.Dir(*cfg)); err != nil {
					panic(err)
				}
			}
			gamewire.SetPermanentItems(permanentItems, gameplay.TimedItems)
		}
	}
	var paradoxCatalog567 catalog.ParadoxCatalog567
	if *paradoxPreview567 {
		if !login567 || pvfArchive == nil || *localRaids != "true" {
			panic("paradox preview requires current local source")
		}
		var err error
		paradoxCatalog567, err = catalog.LoadParadox567(pvfArchive.Snapshot().Checksum)
		if err != nil {
			panic(err)
		}
	}
	var engravedRules567 *catalog.EngravedRules567
	var engravedSource567 *pvf.Archive
	engravedObservationActive567 := false
	if *engravedPath567 != "" {
		if !login567 {
			panic("engraved source requires 56.7.15")
		}
		var err error
		engravedSource567, err = pvf.OpenScriptCache(*engravedPath567)
		if err != nil {
			panic(err)
		}
		defer engravedSource567.Close()
		engravedRules567, err = catalog.LoadEngravedRules567(engravedSource567)
		if err != nil {
			panic(err)
		}
	}
	if *engravedObserve567 && (engravedRules567 == nil || *localRaids != "true") {
		panic("engraved observation requires real source and local raids")
	}
	var legacy83_95Source567 *pvf.Archive
	var legacy83_95Rules567 map[uint32]*catalog.LegacyRoute567
	if *legacy83_95Path567 != "" {
		if !login567 {
			panic("legacy 83/95 source requires exact 56.7.15")
		}
		var err error
		legacy83_95Source567, err = pvf.OpenScriptCache(*legacy83_95Path567)
		if err != nil {
			panic(err)
		}
		defer legacy83_95Source567.Close()
		legacy83_95Rules567, err = catalog.LoadLegacy83_95Rules567(legacy83_95Source567)
		if err != nil {
			panic(err)
		}
	}
	if *legacy83_95Observe567 && (legacy83_95Source567 == nil || *localRaids != "true") {
		panic("legacy 83/95 observation requires verified source and local raids")
	}
	if *auctionRoomSource567 != "" && (!login567 || *localRaids != "true") {
		panic("auction room observation requires 56.7.15 local channels")
	}
	var ordinaryLocalTypes567 []uint32
	if *weiyangSelectOpt == "true" {
		if !cn56 || *scriptFixture == "" || *channelPortBase == 0 {
			panic("Weiyang selector requires real channel fixture and local port base")
		}
		if e = validateWeiyangDirectory567(dirConfig, channelTownTable, &wc); e != nil {
			panic(e)
		}
		ordinaryLocalTypes567 = []uint32{69}
	}
	var cloister *catalog.Cloister
	if cn567 {
		var err error
		cloister, err = loadCloister(filepath.Dir(*events567Path), &wc, &qc, store)
		if err != nil {
			panic(fmt.Errorf("load nightmare cloister: %w", err))
		}
	}
	var raids localRaidChannels
	var conquests conquestDirectory
	if *nativeNightmare567 == "true" && (*localRaids != "true" || pvfArchive == nil) {
		panic("nightmare fame requires local raids and exact script cache")
	}
	var worldBossRules *catalog.WorldBossRule
	if login567 && pvfArchive != nil && pvfArchive.Snapshot().Checksum == catalog.WorldBoss567Source {
		worldBossRules, e = catalog.LoadWorldBoss567(pvfArchive.Snapshot().Checksum)
		if e != nil {
			panic(e)
		}
	}
	if *nativeWorldBoss567 == "true" && (*localRaids != "true" || worldBossRules == nil) {
		panic("world boss requires local raids and exact source cache")
	}
	recruitment := make(map[uint32]catalog.RaidRecruitment)
	if *localRaids == "true" {
		if cn56 && pvfArchive != nil && pvfArchive.Format() == pvf.FormatScriptCache {
			conquests, e = loadConquests(pvfArchive)
			if *nativeNightmare567 == "true" {
				course := conquests[109]
				if course == nil {
					panic("nightmare challenge source missing")
				}
				if err := catalog.ValidateNightmare567(pvfArchive, course.rule); err != nil {
					panic(err)
				}
				course.nightmareNative = true
			}
			if *nativeWorldBoss567 == "true" {
				rule, wb, err := catalog.ImportWorldBossRoute(pvfArchive)
				if err != nil {
					panic(err)
				}
				conquests[113] = &conquestCourse{rule: rule, worldBoss: wb}
			}
			if e != nil {
				fmt.Fprintln(os.Stderr, "conquest routes:", e)
			}
		}
		if *nativeEmber == "true" {
			if !login567 || !permanentItems || pvfArchive == nil || *emberSourceDir == "" {
				panic("native Ember requires 56.7.15 source")
			}
			r, err := catalog.ImportEmber567(pvfArchive, *emberSourceDir)
			if err != nil {
				panic(err)
			}
			conquests[130] = emberCourse567(r)
		}
		if *nativeDream == "true" {
			if !login567 || !permanentItems || pvfArchive == nil || *dreamSourceDir == "" {
				panic("native Dream Tower source required")
			}
			r, err := catalog.ImportDreamTower567(pvfArchive, *dreamSourceDir)
			if err != nil {
				panic(err)
			}
			conquests[100] = dreamCourse567(r)
		}
		preObservationDirectory := dirConfig
		var asrahanPreLobby world.AsrahanPreLobby567
		if *asrahanPreObserve567 {
			if !login567 || preObservationDirectory.LocalChannelRows()[world.AsrahanPreChannel567] == 0 {
				panic("asrahan pre observation unavailable: actual msg10 type92 required")
			}
			var preErr error
			asrahanPreLobby, preErr = world.InstallAsrahanPreLobby567(pvfArchive, &wc, channelTownTable)
			if preErr != nil {
				panic(preErr)
			}
		}
		oldDirectory567 := dirConfig
		if *engravedObserve567 {
			if oldDirectory567.LocalChannelRows()[world.EngravedChannel567] == 0 {
				fmt.Fprintln(os.Stderr, "engraved observation unavailable: authentic msg10 lacks type127")
			} else {
				if err := catalog.InstallEngravedQuests567(engravedSource567, &wc, &qc, &gameplay); err != nil {
					panic(err)
				}
				if err := world.InstallEngravedChannel567(engravedSource567, &wc, channelTownTable); err != nil {
					panic(err)
				}
				engravedObservationActive567 = true
			}
		}
		if *paradoxPreview567 {
			if err := world.InstallParadoxChannel567(pvfArchive, channelTownTable, &wc); err != nil {
				panic(err)
			}
		}
		dirConfig, raids, e = withLocalRaidsAndOrdinary(dirConfig, channelTownTable, &wc, &qc, ordinaryLocalTypes567, conquests)
		if e != nil {
			panic(e)
		}
		if engravedObservationActive567 {
			if err := addEngravedObservationChannel567(oldDirectory567, &raids, true); err != nil {
				panic(err)
			}
			dirConfig, e = oldDirectory567.WithLocalChannelTypes(append(append([]uint32(nil), raids.types...), ordinaryLocalTypes567...)...)
			if e != nil {
				panic(e)
			}
		}
		if *paradoxPreview567 {
			if e = addParadoxChannel567(oldDirectory567, &raids); e != nil {
				panic(e)
			}
			dirConfig, e = oldDirectory567.WithLocalChannelTypes(append(append([]uint32(nil), raids.types...), ordinaryLocalTypes567...)...)
			if e != nil {
				panic(e)
			}
		}
		if *asrahanPreObserve567 {
			if e = addAsrahanPreObservation567(preObservationDirectory, &raids, asrahanPreLobby); e != nil {
				panic(e)
			}
			dirConfig, e = preObservationDirectory.WithLocalChannelTypes(append(append([]uint32(nil), raids.types...), ordinaryLocalTypes567...)...)
			if e != nil {
				panic(e)
			}
		}
		if *legacy83_95Observe567 {
			if err := addLegacy83_95Observation567(oldDirectory567, &raids, &qc, legacy83_95Source567, legacy83_95Rules567, true); err != nil {
				panic(err)
			}
			dirConfig, e = oldDirectory567.WithLocalChannelTypes(append(append([]uint32(nil), raids.types...), ordinaryLocalTypes567...)...)
			if e != nil {
				panic(e)
			}
		}
		if *auctionRoomSource567 != "" {
			a, err := pvf.OpenScriptCache(*auctionRoomSource567)
			if err != nil {
				panic(err)
			}
			defer a.Close()
			room, err := world.ValidateAuctionRoomObservation567(a, &wc, channelTownTable)
			if err != nil {
				panic(err)
			}
			if err = addAuctionRoomObservation567(oldDirectory567, &raids, room); err != nil {
				panic(err)
			}
			dirConfig, e = oldDirectory567.WithLocalChannelTypes(append(append([]uint32(nil), raids.types...), ordinaryLocalTypes567...)...)
			if e != nil {
				panic(e)
			}
		}
		if *nativeNightmare567 == "true" && !raids.enabled(109) {
			panic("nightmare challenge channel unavailable")
		}
		if *nativeWorldBoss567 == "true" && !raids.enabled(113) {
			panic("world boss actual channel row/town admission unavailable")
		}
		for _, route := range localRaidRoutes {
			if route.raid == 0 || !raids.enabled(route.typ) {
				continue
			}
			rule, err := route.recruitment(pvfArchive)
			if err != nil {
				fmt.Fprintf(os.Stderr, "raid recruitment unavailable for channel %d: %v\n", route.typ, err)
				continue
			}
			recruitment[route.typ] = rule
		}
	}
	if *localRaids != "true" && len(ordinaryLocalTypes567) > 0 {
		dirConfig, e = dirConfig.WithLocalChannelTypes(ordinaryLocalTypes567...)
		if e != nil {
			panic(e)
		}
	}
	var recordIdentities []channel.DirectoryRecordIdentity
	if *channelPortBase != 0 {
		dirConfig, recordIdentities, e = dirConfig.WithDirectoryPortBase(*channelPortBase)
		if e != nil {
			panic(e)
		}
	}
	var experts catalog.ExpertJobs
	if *expertPath != "" {
		experts, e = catalog.LoadExpertJobs(*expertPath, starter.Source.Checksum)
		if e != nil {
			panic(e)
		}
	}
	if *oathReinforceWire != "false" && *oathReinforceWire != "true" {
		panic("invalid oath reinforcement wire flag")
	}
	if *oathReinforcePath != "" {
		if !login567 || oathRules == nil {
			panic("oath reinforcement requires 56.7.15 source")
		}
		a, err := pvf.OpenScriptCache(*oathReinforcePath)
		if err != nil {
			panic(err)
		}
		defer a.Close()
		oathReinforceRules, err = catalog.LoadOathReinforceRules567(a)
		if err != nil {
			panic(err)
		}
		if err = oathReinforceRules.ValidatePayments(a); err != nil {
			panic(err)
		}
		if err = store.ImportOathReinforce567(context.Background(), oathReinforceRules); err != nil {
			panic(err)
		}
	}
	if oathReinforceRules != nil {
		oathReinforceFameByRole567 = func(role int64, level byte) uint32 {
			if level < 115 {
				return 0
			}
			v, _ := oathFameCache567.Load(role)
			fame, _ := v.(uint32)
			return fame
		}
	}
	// All database reads occur outside inventory/preview transactions.
	refreshRoleFame567 := func(id int64) error {
		if login567 {
			v, found, e := store.Symbols567(context.Background(), id)
			if e != nil {
				return e
			}
			if found {
				symbolFameCache567.Store(id, v.Fame)
			} else {
				symbolFameCache567.Delete(id)
			}
		}
		if login567 && additionalAccountFame567 != nil {
			missing, e := additionalAccountFame567.refreshStar(id)
			if e != nil {
				return e
			}
			if len(missing) > 0 {
				fmt.Fprintf(os.Stderr, "star fame unresolved role=%d templates=%v\n", id, missing)
			}
		}
		if oathReinforceRules != nil {
			fame, e := store.OathReinforceFame567(context.Background(), id, 115, oathReinforceRules)
			if e != nil {
				return e
			}
			oathFameCache567.Store(id, fame)
		}
		return nil
	}
	if *oathReinforceWire == "true" && oathReinforceRules == nil {
		panic("oath reinforcement wire requires verified payment source")
	}
	questDungeons, e := catalog.LoadDungeons(*questDungeonPath, starter.Source.Checksum)
	if e != nil {
		panic(e)
	}
	var silentTruthScene *catalog.Dungeon
	if *lateStoryPath != "" {
		if !login567 {
			panic("late story requires exact 56.7.15")
		}
		extra, err := pvf.OpenScriptCache(*lateStoryPath)
		if err != nil {
			panic(err)
		}
		defer extra.Close()
		silentTruthScene, err = catalog.InstallLateStory567(extra, &qc, &gameplay, &questDungeons)
		if err != nil {
			panic(err)
		}
		rules, err := catalog.LoadOathReinforceRules567(extra)
		if err != nil {
			panic(err)
		}
		if err = store.ImportOathReinforce567(context.Background(), rules); err != nil {
			panic(err)
		}
		if err = store.EnableEpilogueQuest567(&qc); err != nil {
			panic(err)
		}
	}

	var trainingRooms map[uint32]catalog.Dungeon
	if cn56 && pvfArchive != nil {
		var trainingErr error
		trainingRooms, trainingErr = catalog.ImportTrainingRooms(pvfArchive)
		if trainingErr != nil {
			fmt.Fprintln(os.Stderr, "training rooms unavailable:", trainingErr)
		}
	}
	var seaRoutes catalog.SeaRoutes567
	if login567 && pvfArchive != nil && pvfArchive.Format() == pvf.FormatScriptCache {
		routes, err := catalog.ImportSeaRoutes567(pvfArchive)
		if err == nil {
			ds, skipped, importErr := gameplay.ImportDungeonGameplay(pvfArchive, routes.Dungeons)
			if importErr != nil || len(skipped) != 0 || len(ds.Dungeons) != len(routes.Dungeons.Dungeons) {
				err = fmt.Errorf("sea dungeon actors incomplete: %v %v", importErr, skipped)
			} else {
				routes.Dungeons = ds
				seaRoutes = routes
			}
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "sea routes unavailable:", err)
		}
	}
	var orderDungeons catalog.Dungeons
	var orderLoot *catalog.OrderLoot
	var michaelaHome catalog.Dungeon
	var michaelaStages map[uint32]catalog.Dungeon
	if pvfArchive != nil && pvfArchive.Format() == pvf.FormatScriptCache {
		order, orderErr := catalog.ImportOrderDungeons(pvfArchive)
		if orderErr == nil && cn567 {
			orderErr = catalog.ApplyOrderTickets567(&order, events567)
		}
		if orderErr == nil && len(order.Dungeons) > 0 {
			var skipped []string
			orderDungeons, skipped, orderErr = gameplay.ImportDungeonGameplay(pvfArchive, order)
			if len(skipped) > 0 {
				orderErr = fmt.Errorf("incomplete order dungeon actors: %v", skipped)
			}
			if orderErr == nil && cn56 {
				orderLoot, orderErr = catalog.ImportOrderLoot(pvfArchive, &gameplay, login567 && *nativeAbyss567 == "true", login567)
			}
		}
		if orderErr != nil {
			orderDungeons = catalog.Dungeons{}
			fmt.Fprintln(os.Stderr, "order dungeons unavailable:", orderErr)
		}
		if raids.enabled(121) || raids.enabled(126) {
			home, homeErr := catalog.ImportMichaelaHome(pvfArchive)
			if homeErr != nil {
				fmt.Fprintln(os.Stderr, "Michaela home unavailable:", homeErr)
			} else {
				michaelaHome = home
				stages, stageErr := catalog.ImportMichaelaStages(pvfArchive)
				if stageErr != nil {
					fmt.Fprintln(os.Stderr, "Michaela stages unavailable:", stageErr)
				} else {
					michaelaStages = stages
				}
			}
		}
	}
	proficiencyRules, proficiency567, proficiencyErr := proficiencyEnabled567(*proficiencyOption, *clientBuild, pvfArchive)
	if proficiencyErr != nil {
		panic(proficiencyErr)
	}
	if proficiency567 && upgradeTickets == nil {
		panic("proficiency-567 requires matching stackable PVF catalog")
	}
	var solo soloCatalog
	var judgment *catalog.MichaelaJudgment
	if cn56 && raids.enabled(121) && *scriptCache != "" {
		if j, err := loadJudgmentCatalog(filepath.Join(filepath.Dir(*scriptCache), "michaela-56515.db"), michaelaHome); err != nil {
			fmt.Fprintln(os.Stderr, "Michaela Judgment disabled:", err)
		} else {
			judgment = j
		}
	}
	if *localRaids == "true" && pvfArchive != nil {
		solo, e = loadSoloCatalog(pvfArchive, michaelaStages)
		if e != nil {
			fmt.Fprintln(os.Stderr, "solo routes:", e)
		}
	}
	var dungeonFameSnapshot567 []byte
	if login567 && pvfArchive != nil && pvfArchive.Format() == pvf.FormatScriptCache {
		var fameAudit catalog.DungeonFameAudit567
		dungeonFameSnapshot567, fameAudit, e = fullDungeonFameSnapshot567(pvfArchive, solo, conquests, judgment)
		if e != nil {
			panic(fmt.Sprintf("load native dungeon fame snapshot: %v", e))
		}
		fmt.Printf("native dungeon fame lookup: %+v, bytes=%d\n", fameAudit, len(dungeonFameSnapshot567))
	}
	odyssey := loadOdysseyRuntime(*odysseyPath, *odysseyDungeonPath, starter.Source.Checksum)
	if !odyssey.Ready {
		fmt.Fprintln(os.Stderr, "arad odyssey disabled:", odyssey.Problem)
	}
	var journal567 *catalog.OdysseyJournal567
	if login567 && odyssey.Ready && pvfArchive != nil {
		journal567, e = catalog.LoadOdysseyJournal567(pvfArchive, odyssey.Rules)
		if e == nil {
			e = catalog.PrepareOdysseyDungeons(pvfArchive, &odyssey.Dungeons)
		}
		if e == nil {
			odyssey.Drops, e = catalog.LoadOdysseyDrops(pvfArchive, &gameplay)
		}
		if e != nil {
			panic(fmt.Sprintf("Odyssey catalog: %v", e))
		}
	}

	adventure, e := catalog.LoadAdventureCollection(*adventurePath, starter.Source.Checksum)
	if e != nil {
		panic(e)
	}
	var adventureBooks567 *catalog.AdventureBooks567
	if login567 && pvfArchive != nil {
		adventureBooks567, e = catalog.ImportAdventureBooks567(pvfArchive)
		if e != nil {
			fmt.Printf("adventure books 567 disabled: %v\n", e)
		}
	}

	shops, e := catalog.LoadShops(*shopPath, starter.Source.Checksum)
	if e != nil {
		panic(e)
	}
	var odysseyShop catalog.OdysseyShop567
	if login567 && pvfArchive != nil {
		odysseyShop, e = catalog.LoadOdysseyShop567(pvfArchive, shops)
		if e != nil {
			fmt.Printf("odyssey shop disabled: %v\n", e)
		}
	}
	// 本地钱包:点券/积分这类余额。货币行的格位含义还在定位中(configs/local-wallet.json
	// 的 probe 就是用来打标的),所以这里只把配置里的行原样带上,零配置时行为与以前完全一致。
	wallet, e := characters.LoadWallet(*walletPath)
	if e != nil {
		panic(e)
	}
	walletRows := make([]gamewire.ItemRecord, 0, len(wallet.Probe))
	for _, row := range wallet.Probe {
		walletRows = append(walletRows, gamewire.CurrencyRecord(row.Slot, row.Template, row.Amount))
	}
	// The merged local-wallet.json still has legacy 55.9-era probes enabled.
	// They emit old AvatarInventoryList / SpaceItemUpdate / actor_detail shapes
	// which have not been verified against the 56.5 readers. Since the sole
	// entry path now emits builder565 frames, keep all three legacy switches
	// off regardless of the old config values.
	avatarEntryDelivery = false
	avatarCapacityDelivery = false
	avatarActorDetailRefresh = false
	// 进游戏到"推装扮栏存货"之间的等待,见 entry.go 的 avatarRowsDelay 注释。
	avatarRowsDelay = time.Duration(wallet.CeraShopAvatarEntryDelay) * time.Second
	if wallet.CeraShopAvatarRowMode != "" {
		avatarRowMode = wallet.CeraShopAvatarRowMode
	}
	if wallet.CeraShopAvatarChannel != "" {
		avatarChannel = wallet.CeraShopAvatarChannel
	}
	avatarRowLimit = wallet.CeraShopAvatarRowLimit
	var ceraShop catalog.CeraShop
	if *ceraShopPath == "off" {
		fmt.Fprintln(os.Stderr, "Cera shop disabled by -cerashop-catalog off")
	} else {
		ceraShop, e = catalog.LoadCeraShop(*ceraShopPath, starter.Source.Checksum)
		if e != nil {
			panic(e)
		}
	}
	// catalogItem 解析物品的固有属性(种类/是否可堆叠/堆叠上限):**游戏目录 → NPC 商店
	// 目录 → 商城目录**,三层收在 catalog.ItemResolver 里(见 item_lookup.go 的取证说明)。
	// 商城那一层是 2026-09-17 v90 补的:商城的时装既不在 gameplay.json 也不在 NPC 商店
	// 货架上,缺这层就会把"穿时装"的请求拒掉(`item_move_rejected: ... (kind "")`)。
	//
	// 定义在 main 的作用域里(而不是连接处理器内部),是为了让 entry.go 的入口投递也能
	// 通过 itemByTemplate 用到同一份判定(见 itemclass.go)。
	if cn56 && pvfArchive != nil {
		rules, vaultErr := catalog.ImportCNVault(pvfArchive, ceraShop)
		if vaultErr != nil {
			fmt.Fprintln(os.Stderr, "account vault upgrades unavailable:", vaultErr)
		}
		store.ConfigureVaultCN(rules, upgradeTickets)
	}
	danjinBonuses, e := loadDanjinBonuses(pvfArchive, ceraShop)
	if e != nil {
		panic(e)
	}
	medicines, e := loadShopMedicines(pvfArchive, ceraShop)
	if e != nil {
		panic(e)
	}
	if pvfArchive != nil && cn56 {
		contracts, err := catalog.ImportShopContracts(pvfArchive)
		if err != nil {
			panic(err)
		}
		if err = store.OpenShopContracts(context.Background(), contracts); err != nil {
			panic(err)
		}
		if err = store.OpenFatiguePotions(context.Background()); err != nil {
			panic(err)
		}
	}
	var season567 *seasonShop567
	var passBoosters *passBoosters567
	if cn567 {
		// The event NPC also uses account quotas when the cash shop is off.
		if err := store.OpenSeasonQuota567(context.Background()); err != nil {
			panic(err)
		}
		passBoosters, e = loadPassBoosters567(events567, upgradeTickets, pvfEquipment)
		if e != nil {
			panic(e)
		}
	}
	var historyProducts map[uint32]catalog.HistoryProduct567
	var historyChoices *historyChoices567
	var historyBoosters historyBoosters567
	var fonts567 historyFonts567
	weaponImprintRules, imprintErr := weaponImprintRules567(*weaponImprintOption, *clientBuild, pvfArchive)
	if imprintErr != nil {
		panic(imprintErr)
	}
	var frameSkinCatalog *catalog.FrameSkinCatalog567
	var cutsceneEmoteCatalog *catalog.CutsceneEmoteCatalog567
	var decorationSkinCatalog *catalog.DecorationSkinCatalog567
	if login567 && pvfArchive != nil {
		var e error
		frameSkinCatalog, e = catalog.NewPVFFrameSkinCatalog567(pvfArchive)
		if e != nil {
			panic(fmt.Sprintf("load current frame skins: %v", e))
		}
		cutsceneEmoteCatalog, e = catalog.NewPVFCutsceneEmoteCatalog567(pvfArchive)
		if e != nil {
			panic(fmt.Sprintf("load current cutscene/emoticon skins: %v", e))
		}
		decorationSkinCatalog, e = catalog.NewPVFDecorationSkinCatalog567(pvfArchive)
		if e != nil {
			panic(fmt.Sprintf("load current decoration skins: %v", e))
		}
	}
	weaponSkins567, weaponSkinErr := weaponSkinEnabled567(*weaponSkinOption, *clientBuild, pvfArchive)
	if weaponSkinErr != nil {
		panic(weaponSkinErr)
	}
	var weaponSkinAliases map[uint32]uint32
	if *weaponSkinAliasManifest != "" || *weaponSkinAliasClientPVF != "" || *weaponSkinAliasManifestHash != "" {
		if !weaponSkins567 {
			panic("weapon skin alias requires enabled 56.7 weapon skin")
		}
		weaponSkinAliases, weaponSkinErr = loadWeaponSkinAliases567(*weaponSkinAliasManifest, *weaponSkinAliasClientPVF, *sourceChecksum, *weaponSkinAliasManifestHash)
		if weaponSkinErr != nil {
			panic(weaponSkinErr)
		}
		fmt.Printf("verified weapon avatar visual aliases: %d\n", len(weaponSkinAliases))
	}
	if cn567 && *ceraShopPath != "off" {
		season567, e = loadSeasonShop567(filepath.Join(filepath.Dir(*events567Path), "season-shop-56715.db"), &ceraShop, &gameplay, upgradeTickets, starter, pvfArchive)
		if e != nil {
			panic(e)
		}
		if season567.devil != nil {
			if err := store.OpenDevilContracts(context.Background(), season567.devil); err != nil {
				panic(err)
			}
		}
		historyProducts, e = catalog.LoadHistoryShop567(filepath.Join(filepath.Dir(*events567Path), "history-shop-56715.json"), upgradeTickets)
		if e != nil {
			panic(e)
		}
		historyBoosters, e = loadHistoryBoosters567(historyProducts, upgradeTickets, pvfEquipment)
		if e != nil {
			panic(e)
		}
		fonts567, e = loadHistoryFonts567(historyProducts, upgradeTickets)
		if e != nil {
			panic(e)
		}
		historyChoices, e = loadHistoryChoices567(historyProducts, activities.passes567, upgradeTickets, pvfEquipment, starter, season567)
		if e != nil {
			panic(e)
		}
		for _, id := range append(historyBoosters.choices(), 490718672, 490718673, 490044746, 490044747, 490044748) {
			if err := historyChoices.add(id); err != nil {
				panic(err)
			}
		}
		for _, p := range historyProducts {
			gameplay.TimedItems = append(gameplay.TimedItems, p.ItemID)
		}
		for id := range historyChoices.plans {
			gameplay.TimedItems = append(gameplay.TimedItems, id)
		}
		for _, plan := range activities.passes567 {
			for _, track := range plan.Rewards {
				for _, r := range track {
					gameplay.TimedItems = append(gameplay.TimedItems, r.Template)
				}
			}
		}
		gamewire.SetPermanentItems(permanentItems, gameplay.TimedItems)
	}
	if login567 && upgradeTickets != nil && len(fonts567.skins) == 0 {
		fonts567, e = loadFrameFontCatalog567(upgradeTickets)
		if e != nil {
			panic(fmt.Sprintf("load current frame/font skin catalog: %v", e))
		}
	}
	itemResolver := catalog.NewItemResolver(gameplay, &shops, ceraShop)
	var boxRules catalog.BoxRules
	var avatarBoxes catalog.AvatarBoxes
	if *avatarBoxPath != "" {
		avatarBoxes, e = catalog.LoadAvatarBoxes(*avatarBoxPath, starter.Source.Checksum)
		if e != nil {
			panic(e)
		}
		if activities != nil {
			if err := bindCarnivalOutfit(avatarBoxes, upgradeTickets); err != nil {
				panic(err)
			}
			if cn567 {
				if err := bindAvatars567(avatarBoxes, upgradeTickets, events567); err != nil {
					panic(err)
				}
				if err := bindChampionshipAvatars567(avatarBoxes, historyChoices, events567, &gameplay); err != nil {
					panic(err)
				}
				if err := bindCloneBoxes567(avatarBoxes, upgradeTickets, pvfEquipment); err != nil {
					panic(err)
				}
				if err := medicines.install567(events567); err != nil {
					panic(err)
				}
				if err := events567.Close(); err != nil {
					panic(err)
				}
			}
		}
	}
	if login567 && upgradeTickets != nil {
		if err := installOdysseyMedicines(&medicines, upgradeTickets); err != nil {
			panic(err)
		}
	}
	var itemNames *sql.DB
	if *itemNamesPath != "" {
		absolute, err := filepath.Abs(*itemNamesPath)
		if err != nil {
			panic(err)
		}
		itemNames, e = sql.Open("sqlite", "file:"+filepath.ToSlash(absolute)+"?mode=ro")
		if e != nil {
			panic(e)
		}
		defer itemNames.Close()
		itemNames.SetMaxOpenConns(1)
		var hash string
		if e = itemNames.QueryRow("SELECT value FROM meta WHERE key='source'").Scan(&hash); e != nil || hash != starter.Source.Checksum {
			panic("item names PVF mismatch")
		}
	}
	if *boxPath != "" {
		boxRules, e = catalog.LoadBoxRules(*boxPath, starter.Source.Checksum)
		if e != nil {
			panic(e)
		}
	}
	if (*avatarBoxPath != "" && avatarBoxes.Source.PermanentItems != permanentItems) ||
		(*boxPath != "" && boxRules.Source.PermanentItems != permanentItems) ||
		(*fatiguePotionPath != "" && fatiguePotions.Source.PermanentItems != permanentItems) {
		panic("item lifetime policy mismatch in optional catalog")
	}
	var knightShieldRules567 *catalog.KnightShieldFeature567
	var assaultPlan567 *catalog.AssaultPlan567
	var skyRules567 *catalog.SkyFeature567
	var eventExchangeRules *catalog.EventExchangeRules567
	catalogItem := func(id uint32) (catalog.Item, bool) {
		if login567 && id == catalog.GuildCoinID && upgradeTickets != nil && upgradeTickets.GuildCoinTaskSource567() {
			return upgradeTickets.StackableDef(id)
		}
		if knightShieldRules567 != nil && knightShieldRules567.Physical() {
			if v, ok := knightShieldRules567.Items[id]; ok {
				return v, true
			}
		}
		if skyRules567 != nil {
			if v, ok := skyRules567.Items[id]; ok {
				return v, true
			}
		}
		if eventExchangeRules != nil {
			if v, ok := eventExchangeRules.Items[id]; ok {
				return v, true
			}
		}
		if road != nil && road.Loot != nil {
			if v, ok := road.Loot.Items[id]; ok && v.Stackable {
				return v, true
			}
		}
		if v, ok := avatarBoxes.Items[id]; ok {
			return v.Item, true
		}
		if v, ok := boxRules.Items[id]; ok {
			return v, true
		}
		if v, ok := itemResolver.Item(id); ok {
			return v, true
		}
		if upgradeTickets != nil {
			if v, ok := upgradeTickets.StackableDef(id); ok {
				return v, true
			}
		}
		if pvfEquipment != nil {
			if v, ok := pvfEquipment.Item(id); ok {
				return v, true
			}
		}
		if itemNames != nil {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			v, err := catalog.IndexedAdminItem(ctx, itemNames, id)
			return v, err == nil
		}
		return catalog.Item{}, false
	}
	// Buff registration needs full PVF occupation/type metadata, not a
	// lightweight shop listing for the same template.
	buffLookup := catalogItem
	if login567 {
		buffLookup = buffItemLookup567(pvfEquipment, catalogItem)
	}
	var titleEnchants *catalog.TitleEnchant
	var ordinaryEnchants *catalog.OrdinaryEnchant
	if cn56 && pvfArchive != nil {
		var titleErr error
		titleEnchants, titleErr = catalog.ImportTitleEnchant(pvfArchive)
		if titleErr != nil {
			fmt.Fprintln(os.Stderr, "title enchant unavailable:", titleErr)
		}
		var ordinaryErr error
		ordinaryEnchants, ordinaryErr = catalog.ImportOrdinaryEnchant(pvfArchive, pvfEquipment)
		if ordinaryErr != nil {
			fmt.Fprintln(os.Stderr, "ordinary enchant unavailable:", ordinaryErr)
		} else if ordinaryEnchants != nil {
			if cn567 {
				if err := ordinaryEnchants.BindOrbs567(upgradeTickets); err != nil {
					fmt.Fprintln(os.Stderr, "Romeo event enchantments unavailable:", err)
				}
			}
			if road != nil && road.Loot != nil {
				if err := ordinaryEnchants.BindRoadOrbs(road.Loot); err != nil {
					fmt.Fprintln(os.Stderr, "Road orbs unavailable:", err)
				}
			}
			fameByCard = ordinaryEnchants.CardFame
		}
	}
	var destinyDungeon catalog.Dungeon
	if !destiny3Enabled && !cn567 && cn56 && pvfArchive != nil && itemNames != nil {
		var destinyErr error
		destinyDungeon, destinyErr = loadDestiny(pvfArchive, itemNames)
		if destinyErr != nil {
			fmt.Fprintln(os.Stderr, "destiny event unavailable:", destinyErr)
		}
	}
	itemByTemplate = catalogItem
	if login567 && *renameWire567 {
		if upgradeTickets == nil {
			panic("rename PVF missing")
		}
		if e := store.EnableRename567(context.Background()); e != nil {
			panic(e)
		}
	}
	if login567 && *titleBookWire567 {
		n, e := store.RestoreTitleBook567(context.Background(), titleBookRules, itemByTemplate)
		if e != nil {
			panic(e)
		}
		fmt.Fprintf(os.Stderr, "title book restored: %d original instances\n", n)
	}
	if *collectBoxOpt == "true" {
		var boxErr error
		collectBoxes567, boxErr = configureCollectBox567(store, pvfArchive)
		if boxErr != nil {
			panic(fmt.Sprintf("collectbox compatibility initialization: %v", boxErr))
		}
	}
	var buffCatalog *catalog.BuffSwapCatalog
	var accountVaultRules *catalog.AccountVaultRules
	weddingFeatures := weddingFeatureOptions567{*weddingCeremonyOpt, *weddingCapsuleOpt, *weddingVisitOpt}
	if (weddingFeatures.ceremony || weddingFeatures.capsule || weddingFeatures.visit) && (!login567 || *marriageOpt != "true") {
		panic("marriage feature flags require matching 567 marriage")
	}
	if (weddingFeatures.ceremony || weddingFeatures.visit) && *socialOpt != "true" {
		panic("ceremony/partner visit require actual local social sessions")
	}
	var weddingCeremonyRules *catalog.WeddingCeremonyRules567
	if weddingFeatures.ceremony {
		weddingCeremonyRules, e = catalog.ImportWeddingCeremony567(pvfArchive)
		if e != nil {
			panic(e)
		}
	}
	if weddingFeatures.capsule {
		if e = catalog.ValidateWeddingCapsule567(pvfArchive); e != nil {
			panic(e)
		}
	}
	if weddingFeatures.ceremony || weddingFeatures.capsule || weddingFeatures.visit {
		if e = store.OpenMarriageFeatures567(context.Background()); e != nil {
			panic(e)
		}
	}
	var marriageRules *catalog.MarriageRules
	var humanSocial *socialHub
	if *socialOpt != "false" && *socialOpt != "true" || *socialOpt == "true" && !login567 {
		panic("social compatibility requires 56.7.15")
	}
	if *socialOpt == "true" {
		if err := store.OpenSocial(context.Background()); err != nil {
			panic(err)
		}
		humanSocial = newSocialHub()
	}
	if *marriageOpt != "false" && *marriageOpt != "true" || *marriageOpt == "true" && !login567 {
		panic("marriage compatibility requires 56.7.15")
	}
	if *marriageOpt == "true" {
		if pvfArchive == nil {
			panic("marriage requires matching PVF")
		}
		var marriageErr error
		marriageRules, marriageErr = catalog.ImportMarriage(pvfArchive)
		if marriageErr != nil {
			panic(marriageErr)
		}
		if marriageErr = store.OpenMarriage(context.Background()); marriageErr != nil {
			panic(marriageErr)
		}
	}
	if *accountVaultOpt != "false" && *accountVaultOpt != "true" || *accountVaultOpt == "true" && !login567 {
		panic("account vault compatibility requires 56.7.15")
	}
	useNativeVault, vaultModeErr := store.ResolveAccountVault567(context.Background(), *accountVaultOpt == "true")
	if vaultModeErr != nil {
		panic(vaultModeErr)
	}
	if !useNativeVault && *accountVaultOpt == "true" {
		fmt.Fprintln(os.Stderr, "existing Go account vault retained; native vault import skipped")
	}
	if useNativeVault {
		if !login567 {
			panic("existing native account vault requires 56.7.15")
		}
		if pvfArchive == nil {
			panic("account vault requires matching PVF")
		}
		var vaultErr error
		accountVaultRules, vaultErr = catalog.ImportAccountVault(pvfArchive)
		if vaultErr != nil {
			panic(vaultErr)
		}
	}
	if *buffSwapOpt != "false" && *buffSwapOpt != "true" || *buffSwapOpt == "true" && !login567 {
		panic("buff switch compatibility requires 56.7.15")
	}
	if login567 && *buffSwapOpt == "true" {
		if pvfArchive == nil {
			panic("buff switch requires source catalog")
		}
		var buffErr error
		buffCatalog, buffErr = catalog.ImportBuffSwap(pvfArchive)
		if buffErr != nil {
			panic(buffErr)
		}
	}
	if *sharedMaterialOpt != "true" && *sharedMaterialOpt != "false" || *sharedMaterialOpt == "true" && !login567 {
		panic("shared materials require 56.7.15")
	}
	sharedMaterialActive, sharedMaterialErr := store.SharedMaterialConfigured(context.Background())
	if sharedMaterialErr != nil {
		panic(sharedMaterialErr)
	}
	sharedMaterialActive = sharedMaterialActive || *sharedMaterialOpt == "true"
	if sharedMaterialActive {
		if !login567 {
			panic("existing native shared materials require matching client")
		}
		if err := catalog.ValidateSharedMaterials(catalogItem); err != nil {
			panic(err)
		}
	}
	if cn56 {
		if sharedMaterialActive {
			if err := store.ConfigureNativeMaterialSlotsCN(context.Background()); err != nil {
				panic(err)
			}
		} else {
			if err := store.EnableSharedMaterialsCN(context.Background()); err != nil {
				panic(err)
			}
		}
	}

	if accountVaultRules != nil {
		store.ConfigureMigratedVaultCN(accountVaultRules, catalogItem)
	}
	var weiyangRules567 *catalog.WeiyangCatalog567
	if *weiyangSelectOpt != "false" && *weiyangSelectOpt != "true" || *weiyangSelectOpt == "true" && !login567 {
		panic("Weiyang selector requires exact 56.7.15")
	}
	if *weiyangSelectOpt == "true" {
		weiyangRules567, e = catalog.ImportWeiyangCatalog567(pvfArchive)
		if e != nil {
			panic(e)
		}
	}
	workshopOpts := workshopOptions567{*workshopEmblemDisjoint, *workshopEmblemUpgrade, *workshopAvatarDye, *workshopAvatarDisjoint, *workshopAvatarRecast, *workshopAvatarConvert}
	if workshopOpts.any() && !login567 {
		panic("workshop compatibility requires 56.7.15")
	}
	workshopDyeWire567 = workshopOpts.dye
	var workshopDisjointRules *catalog.AvatarDisjointRules567
	var workshopRecastRules *catalog.AvatarRecastRules567
	if workshopOpts.avatarDisjoint {
		workshopDisjointRules, e = catalog.ImportAvatarDisjoint567(pvfArchive)
		if e != nil {
			panic(e)
		}
	}
	if workshopOpts.recast {
		workshopRecastRules, e = catalog.ImportAvatarRecast567(pvfArchive, pvfEquipment)
		if e != nil {
			panic(e)
		}
	}
	var explorerRules *catalog.ExplorerCatalog
	if login567 && pvfArchive != nil {
		if rules, err := catalog.ImportExplorerCatalog(pvfArchive); err == nil {
			explorerRules = rules
		} else {
			fmt.Fprintln(os.Stderr, "explorer bonuses unavailable:", err)
		}
	}
	var explorerWalletRules *catalog.ExplorerWalletCatalog
	if *explorerWalletOpt != "false" && *explorerWalletOpt != "true" || *explorerWalletOpt == "true" && !login567 {
		panic("explorer wallets require matching 56.7.15")
	}
	if *explorerWalletOpt == "true" {
		var e error
		explorerWalletRules, e = catalog.ImportExplorerWallet(pvfArchive)
		if e != nil {
			panic(e)
		}
	}
	var cashLimitRules map[uint32]catalog.CashLimitRule
	if login567 && *ceraShopPath != "off" {
		var e error
		cashLimitRules, e = catalog.ImportCashLimitRules(pvfArchive)
		if e != nil {
			panic(e)
		}
	}
	var cubeRules *catalog.CubeContractCatalog
	if *cubeOpt != "true" && *cubeOpt != "false" || *cubeOpt == "true" && (!login567 || !sharedMaterialActive) {
		panic("cube contract requires matching 56.7.15 and native shared materials")
	}
	if *cubeOpt == "true" {
		var e error
		cubeRules, e = catalog.ImportCubeContract(pvfArchive)
		if e != nil {
			panic(e)
		}
	}
	oddActorDetailEnabled567 = login567
	if login567 {
		store.EnableOddInventoryCompatibility(catalogItem, func(id byte) string {
			p, err := starter.Profession(id)
			if err != nil {
				return ""
			}
			return p.Job
		})
	}
	fameByTemplate = func(id uint32) (uint32, error) {
		return gameplay.EquipmentFame(id, pvfEquipment)
	}
	if login567 && pvfArchive != nil && upgradeTickets != nil && pvfEquipment != nil {
		seasonFame, e := catalog.LoadSeasonFame567(pvfArchive)
		if e != nil {
			panic(fmt.Sprintf("load current season fame: %v", e))
		}
		if e = installAdditionalAccountFame567(store, &seasonFame, pvfEquipment, upgradeTickets); e != nil {
			panic(fmt.Sprintf("restore current role fame: %v", e))
		}
	}
	var localNightmareFame567 *nightmareDynamicFame567
	if *nightmareLocalFameDir567 != "" {
		course := conquests[109]
		if !login567 || course == nil || !course.nightmareNative || len(dungeonFameSnapshot567) == 0 {
			panic("local monthly nightmare fame requires exact native challenge configuration")
		}
		localNightmareFame567 = &nightmareDynamicFame567{dir: *nightmareLocalFameDir567, sample: func() ([]nightmareFameMember567, error) {
			return actualNightmareFameMembers567(store, refreshRoleFame567)
		}}
		course.nightmareDynamicFame = localNightmareFame567
		if _, err := localNightmareFame567.resolve(time.Now()); err != nil {
			fmt.Fprintln(os.Stderr, "nightmare local monthly fame unavailable:", err)
		}
		// Capture the first available tick after China 06:00 month boundary,
		// even without any active challenger. resolve serializes all callers.
		stop := make(chan struct{})
		defer close(stop)
		go func() {
			ticker := time.NewTicker(30 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case now := <-ticker.C:
					if _, err := localNightmareFame567.resolve(now); err != nil {
						fmt.Fprintln(os.Stderr, "nightmare monthly snapshot:", err)
					}
				case <-stop:
					return
				}
			}
		}()
	}
	if wc.Source.Checksum != starter.Source.Checksum || qc.Source.Checksum != starter.Source.Checksum {
		panic("world/quest PVF mismatch")
	}
	if e = store.OpenWorld(context.Background()); e != nil {
		panic(e)
	}
	log, e := os.OpenFile(filepath.Join(*out, "events.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if e != nil {
		panic(e)
	}
	defer log.Close()
	var mu sync.Mutex
	event := func(v map[string]any) {
		mu.Lock()
		defer mu.Unlock()
		v["time"] = time.Now().UTC()
		b, _ := json.Marshal(v)
		fmt.Fprintln(log, string(b))
		log.Sync()
		fmt.Println(string(b))
	}
	if login567 && upgradeTickets != nil && upgradeTickets.GuildCoinTaskSource567() {
		n, e := store.NormalizeGuildCoinTaskPageWithReport567(context.Background(), upgradeTickets, func(role int64) {
			event(map[string]any{"kind": "guild_coin_task_page_deferred", "role": role, "reason": "task_bag_full"})
		})
		if e != nil {
			panic(e)
		}
		event(map[string]any{"kind": "guild_coin_task_page_normalized", "roles": n})
	}
	eventInventoryActive, eventInventoryErr := store.EventInventoryConfigured567(context.Background())
	if eventInventoryErr != nil {
		panic(eventInventoryErr)
	}
	if *knightShieldPhysicalOpt567 && *knightShieldPath567 == "" {
		panic("physical shield requires preview path and actual physical cache")
	}
	if *knightShieldPath567 != "" {
		if !login567 {
			panic("shield preview requires 567")
		}
		a, e := pvf.OpenScriptCache(*knightShieldPath567)
		if e != nil {
			panic(e)
		}
		knightShieldRules567, e = catalog.LoadKnightShieldFeature567(a)
		if e == nil && *knightShieldPhysicalOpt567 {
			e = knightShieldRules567.BindPhysical(a, pvfEquipment)
			if e == nil && upgradeTickets != nil {
				upgradeTickets.RegisterSeason567(&gameplay, knightShieldRules567.Items, nil)
			}
		}
		a.Close()
		if e != nil {
			panic(e)
		}
		event(map[string]any{"kind": "knight_shield_preview", "rules": len(knightShieldRules567.Rules)})
	}
	if *assaultPreviewPath567 != "" {
		if !login567 {
			panic("assault preview requires 567")
		}
		a, e := pvf.OpenScriptCache(*assaultPreviewPath567)
		if e != nil {
			panic(e)
		}
		assaultPlan567, e = catalog.LoadAssaultPlan567(a)
		a.Close()
		if e != nil {
			panic(e)
		}
		event(map[string]any{"kind": "assault_selection_preview", "world": assaultPlan567.World, "missions": len(assaultPlan567.Missions)})
	}
	if *skyPath567 != "" {
		if !login567 || !permanentItems || !sharedMaterialActive {
			panic("sky preview requires 567, permanent item policy and native shared materials")
		}
		a, e := pvf.OpenScriptCache(*skyPath567)
		if e != nil {
			panic(e)
		}
		skyRules567, e = catalog.LoadSkyFeature567(a)
		a.Close()
		if e != nil {
			panic(e)
		}
		eventInventoryActive = true
		upgradeTickets.RegisterSeason567(&gameplay, skyRules567.Items, nil)
		event(map[string]any{"kind": "sky_preview_loaded", "source": skyRules567.Rules.Source, "routes": len(skyRules567.Rules.Routes)})
	}
	if *eventExchangePath != "" {
		if !login567 || !permanentItems || (road == nil && !destiny3Enabled) {
			panic("event exchanges require matching active 56.7.15 local permanent event")
		}
		eventExchangeRules, eventInventoryErr = loadEventExchange567(*eventExchangePath, &gameplay, upgradeTickets, pvfEquipment, ordinaryEnchants, &medicines, &fatiguePotions, event)
		if eventInventoryErr != nil {
			panic(eventInventoryErr)
		}
		eventInventoryActive = true
		gamewire.SetPermanentItems(permanentItems, gameplay.TimedItems)
	}
	if login567 {
		event(map[string]any{"kind": "proficiency_567_gate", "enabled": proficiency567, "requested": *proficiencyOption, "client_build": *clientBuild, "max_honor_level": proficiencyRules.MaxLevel(), "client_acceptance": "pending_C30_N37_replay"})
		event(map[string]any{"kind": "skill_rules_567_ready", "backstep_refunds": refundedBacksteps, "reset": 483, "batch_move": 2179})
	}
	if journal567 != nil {
		event(map[string]any{"kind": "odyssey_ready", "patch": "v5", "dungeons": len(odyssey.Dungeons.Dungeons), "chapters": len(journal567.Chapters), "nodes": len(journal567.Nodes), "level_cap": journal567.MaxLevel, "shop_rows": odysseyShop.Len()})
	}
	if activities != nil {
		if cn567 {
			event(map[string]any{"kind": "client_profile_loaded", "content": "56.7.15.0", "source": activitySource567, "protocol_baseline": *clientBuild, "first_login_command": firstGate})
			event(map[string]any{"kind": "weapon_skin_567_gate", "enabled": weaponSkins567, "requested": *weaponSkinOption, "client_build": *clientBuild, "category4_acceptance": "pending_client_replay"})
			if historyChoices != nil {
				event(map[string]any{"kind": "local_claims_loaded", "products": len(historyProducts), "selectors": len(historyChoices.plans), "boosters": len(historyBoosters), "passes": len(activities.passes567)})
			}
		}
		event(map[string]any{"kind": "local_activities_loaded", "ids": activities.ids, "calendar": len(activities.calendar), "boxes": len(activities.boxes), "equipment_discount": armory.eventDiscount})
	}
	if *guildStatsPreviewFlag && !*guildProgressPreviewFlag {
		panic("guild stats preview requires guild progression preview")
	}
	var guildProgressRules *catalog.GuildProgressRules
	if *guildProgressPreviewFlag {
		if !login567 || !*guildMembershipPreviewFlag {
			panic("guild progression requires exact 56.7.15 membership preview")
		}
		var err error
		guildProgressRules, err = catalog.ImportGuildProgressRules(pvfArchive)
		if err != nil {
			panic(err)
		}
	}
	var guildPreviewRules *catalog.GuildRules
	if *guildReadonlyPreview || *guildMembershipPreviewFlag {
		if !login567 {
			panic("guild read-only preview requires exact 56.7.15.0 build")
		}
		rules, err := catalog.ImportGuildRules(pvfArchive)
		if err != nil {
			panic(err)
		}
		guildPreviewRules = &rules
		event(map[string]any{"kind": "guild_readonly_preview_enabled", "founding_gold": rules.FoundingGold, "weekly_contribution_aim": rules.WeeklyContribAim, "reset_day": rules.WeeklyResetDay})
	}
	if *scriptCache != "" {
		event(map[string]any{
			"kind": "script_cache_loaded", "source": starter.Source.Checksum, "scripts": pvfArchive.FileCount(), "primeval_road": road != nil, "destiny3_town": destiny3Enabled,
			"destiny3_missions":       activities != nil && activities.trialMissions567,
			"training_rooms":          len(trainingRooms),
			"michaela_judgment_lobby": judgment != nil,
			"michaela_judgment_solo":  judgment != nil,
			"permanent_items":         permanentItems, "destiny_dungeon": destinyDungeon.ID, "title_enchant": titleEnchants != nil, "ordinary_enchant": ordinaryEnchants != nil,
			"timed_templates": len(gameplay.TimedItems),
			"quests":          len(qc.Quests), "mazes": len(questDungeons.Dungeons), "professions": len(starter.Professions),
			"order_mazes": len(orderDungeons.Dungeons), "order_loot": orderLoot != nil, "cn_mail": cn56, "solo_raids": len(solo.raids), "solo_legions": len(solo.legions), "solo_rewards": len(solo.pools), "raid_mode_count": solo.modeCount(), "michaela_weekly": len(solo.weekly), "legion_rewards": len(solo.legionRewards), "mist_hard": len(solo.pools[11]["hard"]), "michaela_home": michaelaHome.ID, "michaela_stages": len(michaelaStages),
			"towns": len(wc.Towns), "areas": len(wc.Areas), "monsters": len(gameplay.Monsters),
			"drop_candidates": len(gameplay.DropCandidates), "shop_catalogs": len(shops.Shops),
			"cera_products": len(ceraShop.Products), "weighted_boxes": len(boxRules.Boxes),
			"avatar_boxes": len(avatarBoxes.Boxes), "expert_jobs": len(experts.Jobs),
			"missing_rules": gameplay.PendingRules, "item_index": itemNames != nil,
		})
	}
	if channelTownTable != nil {
		event(map[string]any{
			"kind": "channel_town_table_loaded", "rooms": len(channelTownTable.Rooms),
			"raid_types":       raids.types,
			"conquest_routes":  len(conquests),
			"raid_recruitment": len(recruitment),
			"admissions":       len(channelTownTable.Admissions),
			"rooms_path":       world.ChannelInfoTablePath,
			"admissions_paths": []string{world.ChannelEnterableTablePath, world.ChannelDetailsTablePath},
		})
	}
	if amplification != nil {
		event(map[string]any{
			"kind": "amplify_catalog_loaded", "source_path": amplification.Source.Path,
			"source_sha256": amplification.Source.Checksum, "source_size": amplification.Source.Size,
			"books": len(amplification.Books), "minimum_level": amplification.MinimumEquipmentLevel,
			"options": len(amplification.OptionNames), "rarities": len(amplification.RarityNames),
		})
	}
	if upgradeTickets != nil {
		event(map[string]any{
			"kind": "upgrade_ticket_catalog_loaded", "source_path": upgradeTickets.Source.Path,
			"source_sha256": upgradeTickets.Source.Checksum, "source_size": upgradeTickets.Source.Size,
			"rows_normal": upgradeTickets.RowsNormal, "rows_amplify": upgradeTickets.RowsAmplify,
			"tickets":         upgradeTickets.TicketFamilies(),
			"ticket_families": []string{"fixed_reinforce", "fixed_amplify", "portable_reinforce", "portable_amplify"},
		})
	} else {
		event(map[string]any{"kind": "upgrade_ticket_catalog_missing", "error": "start server with -pvf-path to load etc/upgrade.etc and etc/amplifyupgrade.etc"})
	}
	if forgeCatalog != nil {
		event(map[string]any{
			"kind": "forge_catalog_loaded", "source_path": forgeCatalog.Source.Path,
			"source_sha256": forgeCatalog.Source.Checksum, "source_size": forgeCatalog.Source.Size,
			"max": forgeCatalog.Maximum, "levels": len(forgeCatalog.Levels),
			"grade_materials": len(forgeCatalog.GradeMaterials), "modern_materials": len(forgeCatalog.ModernMaterials),
			"rarity_weights": len(forgeCatalog.RarityWeights), "modern_rarity_weights": len(forgeCatalog.ModernRarityWeights),
		})
	} else {
		event(map[string]any{"kind": "forge_catalog_missing", "error": "start server with -pvf-path to load etc/upgrade_separate.etc"})
	}
	game, e := net.Listen("tcp4", *gameAddr)
	if e != nil {
		panic(e)
	}
	defer game.Close()
	directory, e := net.Listen("tcp4", *channelAddr)
	if e != nil {
		panic(e)
	}
	defer directory.Close()
	b, _ := json.MarshalIndent(map[string]any{"channel": directory.Addr().String(), "game": game.Addr().String(), "pid": os.Getpid(), "real_client_character_created": false}, "", "  ")
	if e = os.WriteFile(filepath.Join(*out, "run.json"), b, 0644); e != nil {
		panic(e)
	}
	var desktopSessions desktopConnections
	go func() {
		for {
			conn, e := directory.Accept()
			if e != nil {
				return
			}
			if !desktopSessions.add(conn) {
				continue
			}
			go func() {
				defer desktopSessions.done(conn)
				event(map[string]any{"kind": "channel_connected"})
				e := channel.Handle(conn, dirConfig, game.Addr().String(), event)
				msg := ""
				if e != nil {
					msg = e.Error()
				}
				event(map[string]any{"kind": "channel_finished", "success": e == nil, "error": msg})
			}()
		}
	}()
	type gameAccept struct {
		conn net.Conn
		port int
	}
	incoming := make(chan gameAccept, 64)
	acceptInto := func(l net.Listener) {
		for {
			conn, e := l.Accept()
			if e != nil {
				return
			}
			port := 0
			if a, ok := l.Addr().(*net.TCPAddr); ok {
				port = a.Port
			}
			incoming <- gameAccept{conn: conn, port: port}
		}
	}
	go acceptInto(game)
	recordByPort := map[int]channel.DirectoryRecordIdentity{}
	for _, id := range recordIdentities {
		recordByPort[id.Port] = id
	}
	if len(recordIdentities) > 0 {
		var listeners []net.Listener
		for _, rec := range recordIdentities {
			l, le := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", rec.Port))
			if le != nil {
				panic(fmt.Sprintf("channel port %d: %v", rec.Port, le))
			}
			listeners = append(listeners, l)
			go acceptInto(l)
		}
		event(map[string]any{"kind": "channel_ports_ready", "count": len(listeners), "first": recordIdentities[0].Port, "last": recordIdentities[len(recordIdentities)-1].Port})
		defer func() {
			for _, l := range listeners {
				l.Close()
			}
		}()
	}
	var packages510 package510Gate
	var resumedConquests conquestResumes
	var localChat localMegaphones
	go func() {
		for ac := range incoming {
			conn := ac.conn
			if !desktopSessions.add(conn) {
				continue
			}
			selected := recordByPort[ac.port]
			go func() {
				defer desktopSessions.done(conn)
				c := c
				var diag *disconnect567
				if cn56 {
					diag = &disconnect567{legacy: !login567}
					defer func() { diag.report(c.Type, event) }()
				}
				defer conn.Close()
				// Per-connection copy of the channel identity: a record served on
				// its own port answers with both its own directory group (server)
				// and its own channel number. With only ChannelID replaced, the
				// client resolved names in the config server's script block and
				// showed another section's channel for the same number.
				if selected.Port != 0 {
					c = c.WithRecordIdentity(selected)
				}
				event(map[string]any{"kind": "game_connected", "local_port": ac.port,
					"record_gid": selected.GID, "record_ordinal": selected.Ordinal,
					"record_channel_no": selected.ChannelNo, "identity_server": c.ServerID,
					"identity_channel": c.ChannelID, "identity_type": c.Type})
				socialChannelNo := uint16(selected.ChannelNo)
				if socialChannelNo == 0 {
					socialChannelNo = uint16(c.ChannelID)
				}
				base := fmt.Sprintf("game-%d", time.Now().UnixNano())
				var oathXPReplay oathXPReplay567
				hello, channelInfo565, e := prepareChannelHello(c, cn56)
				if e != nil {
					event(map[string]any{"kind": "game_bootstrap_error", "error": e.Error()})
					return
				}
				keys := channelInfo565.keys
				if _, e = conn.Write(hello); e != nil {
					return
				}
				event(map[string]any{"kind": "game_bootstrap_sent", "bytes": len(hello), "includes_channel_info": channelInfo565.sent})
				// INFO: the login reply payload[3] carries the channel row's declared
				// type (CN 56.5.15.0 channelLoginResponse writes ch.Type there).
				officialSession, officialErr := newLoginSession(keys, byte(c.Type))
				if officialErr != nil {
					event(map[string]any{"kind": "official_login_init_error", "channel_type": c.Type, "error": officialErr.Error()})
					return
				}
				officialActive := true
				prelogged, prechecked, logged := false, false, false
				var selected *characters.Role
				var disguiseState activeDisguise567
				var guildMembership guildMembershipPreview
				var guildGuardianHUD guildGuardianHUD567
				var guildTrainerDungeon guildTrainerDungeon567
				var collectBoxSession collectBoxSession567
				var lastHotkeySeq uint16
				var activity activitySession
				defer activity.stop()
				var mailAlarmRole int64
				mailAlarmCount := -1
				cnMailReady := false
				var currentSkillTrees [2][]gamewire.Skill
				var humanClient *socialClient
				var knightShieldSentRole int64
				var skySentRole int64
				var assaultSentRole int64
				var assaultSentDay string
				var skyPoll time.Time
				var skyLast []byte
				var eventInvRole, eventInvRevision int64
				var eventInvPoll time.Time
				var materialRole, materialRevision int64
				var cubeRole int64
				var cubeLast byte
				var cubePoll time.Time
				var materialPoll time.Time
				defer func() {
					if humanSocial != nil {
						humanSocial.detach(humanClient)
					}
				}()
				var buffRole int64
				var accountVaultSentRole int64
				var marriageSentRole int64
				var marriageTown, marriageArea uint32
				var buffLast []byte
				buffDirty := true
				var lastSkill skillReceipt
				var tutorialSession *tutorial.Session
				defer func() {
					if tutorialSession != nil && tutorialSession.Arbitrator != nil {
						_ = store.AbandonArbitrator567(context.Background(), tutorialSession.Role, tutorialSession.Run)
					}
				}()
				var aiCompanion aiCompanion567
				var titleProgress titleProgressSession567
				var titleLoginOwner int64
				var titleBookLoginOwner int64
				var avatarPresetLoginOwner int64
				var moodLoginOwner int64
				var npcFavorLoginOwner int64
				var renameRoster []int64
				var rosterBackgroundReady bool
				var rosterBackgroundSeq uint16
				var rosterBackgroundSeen bool
				var aiLoginOwner int64
				var destiny *destinyRun
				var trial *destiny3Run
				var corridor *cloisterRun
				var lastExit recentDungeonExit
				var preludeExit ascensionExit567
				var storyScene story21029State
				var silentScene silentTruthState567
				var preludeGate *quest.Session
				var training trainingGate
				var preludeReturned *quest.Session
				var preludeReturnedUntil time.Time
				var deferredBirth []entryPacket
				landingPending := false
				// DNF-057:当前客户端在城镇场景激活时(CNTownModule::Proc → 14709a890)
				// 清空装备名望比较表 14f0d0120 并只从主背包/时装/宠物管理器重登记,
				// 穿戴(空间3)只在 NOTI14 处理时登记一次;因此每次发出城镇落点(NOTI23)后,
				// 在客户端激活场景后的第一条 CMD35 再补发一次穿戴列表。
				wornRefreshPending := false
				// DNF-057 补充(2026-09-16 用户实测):登录落在赛丽亚房间时客户端不发 CMD35,
				// 上面的补发永远不触发,每次上线背包都先出现箭头,换角色再换回(经城镇 CMD35)
				// 才正常。因此城镇落点(NOTI23)之后再加两条兜底:登录后第一条
				// CMD2423(UPDATE_NEW_COMBAT_VALUE,v70 实测在入场包后 ~70-150 ms、场景就绪
				// 后出现)和 2.5 s 定时器,各补发一次穿戴列表;CMD35 路径保持不变。
				entryCombatRefreshPending := false
				var wornFallbackAt time.Time
				// All equipment refreshes need the original unexpanded template,
				// even when a CN town entry already sends its full equipment.
				var actorDetailEntryBody []byte
				actorDetailRefreshed := false
				// Inventory delivery belongs to this connection/selection, not all players.
				var avatarRowsAt time.Time
				var avatarBagPending bool
				dungeonWornRefreshPending := false
				var townSession *world.Session
				var questSession *quest.Session
				var skipGate storySkipGate
				var raid raidSession
				var legion legionSession
				var recovery legionRecovery
				var conquest conquestSession
				disconnected := func() {
					now := time.Now()
					if err := recovery.disconnect(now); err != nil {
						event(map[string]any{"kind": "legion_disconnect_error", "error": err.Error()})
					}
					resumedConquests.disconnect(now, &conquest)
				}
				defer disconnected()
				course := conquests[c.Type]
				var skillMaterials skillMaterialUse
				var vaultSession vaultSessionCN
				var emblemSession emblemSession567
				var workshopSession workshopSession567
				var weiyangSelector567 weiyangSelection567
				var weddingFeatureSession weddingFeatureSession567
				var artifactSession artifactSession567
				var teleportVisual townTeleportVisual567
				var lastAppearanceGearChange time.Time
				var championshipShop championshipShopSession567
				var odysseyPurchases odysseyShopSession567
				play := odysseyPlay567{store: store, runtime: &odyssey, config: characters.OdysseyRules567{Rules: &odyssey.Rules, Journal: journal567, Starter: &starter, Quests: &qc, Gameplay: &gameplay}}
				titleUses := make(titleEnchantSession)
				var skillGuide skillGuideSession
				var run soloRun
				megaphone := shopMegaphoneSession{server: byte(c.ServerID), channel: byte(c.ChannelID)}
				defer megaphone.leave()
				var medicineState medicineSession
				var danjinJars danjinJarSession
				openFixedPackage := func(slot uint16, template uint32) (characters.Item, []characters.BoosterGranted, error) {
					if !permanentItems || selected == nil || townSession == nil ||
						len(deferredBirth) != 0 || (tutorialSession != nil && tutorialSession.Active) {
						return characters.Item{}, nil, fmt.Errorf("fixed package needs an active town inventory")
					}
					if roadPackage(road, template) || road != nil && template == catalog.RoadReturnCoupon {
						return openRoadFixed(road, store, *selected, slot, template)
					}
					if upgradeTickets == nil {
						return characters.Item{}, nil, fmt.Errorf("package data unavailable")
					}
					return openCeraPackage(store, itemNames, selected.ID, slot, template, upgradeTickets.StackableDef)
				}
				normalGate := false
				var village dnlVisit
				var trainingRoomGate *tutorial.Session
				var petClockRole int64
				var petClockSession string
				var petTickAt time.Time
				selectorReturnPending := false
				townActivationConfirmed := false
				var weaponSkinLobby weaponSkinLobby567
				var autoCardAt time.Time
				// “开始下个任务”:结果窗 CMD72 {1,1,1} 应答后由服务端主动推送下一剧情副本
				// (客户端 146e64e60 对 action 1 只显示“稍后将移动到下一个地下城”并等待,
				// v70 实测之后不再发 CMD16);延迟 1 s 让客户端先处理应答与紧随的 {1,3,1}。
				var nextDungeonAt time.Time
				var nextDungeon *tutorial.Session
				var frames gamewire.ClientReader
				var sentSequence uint64
				writeGame := func(kind byte, id uint16, body, wire []byte) error {
					_, err := conn.Write(wire)
					if diag != nil {
						diag.written(kind, id, selected != nil, body, err, time.Now())
					}
					return err
				}
				var weekly conquestPanel
				canSyncConquests := func(r characters.Role) bool {
					return cn56 && len(conquests) > 0 && *entryLimit == 0 && r.Mode != characters.CharacterModeOdyssey && r.Level >= 115
				}
				loadConquestPanel := func(r characters.Role, now time.Time) {
					weekly = conquestPanel{}
					if !canSyncConquests(r) {
						return
					}
					p, err := conquests.panel(context.Background(), store, r.ID, now)
					if err != nil {
						event(map[string]any{"kind": "conquest_counts_error", "role": r.ID, "error": err.Error()})
						weekly = conquestPanel{owner: r.ID, until: now.Add(time.Minute)}
						return
					}
					weekly = p
				}
				writePacket := func(kind byte, id uint16, payload []byte) error {
					// N2399 resets the client's whole lookup map. Old nightmare and raid
					// callers still deliver their own trigger, but must never send a subset.
					if login567 && kind == 0 && id == 2399 && len(dungeonFameSnapshot567) > 0 {
						payload = dungeonFameSnapshot567
						if localNightmareFame567 != nil {
							if snapshot, e := localNightmareFame567.resolve(time.Now()); e == nil {
								updated, e := withNightmareMonthlyFame567(payload, snapshot.Fame)
								if e != nil {
									return e
								}
								payload = updated
							} else {
								event(map[string]any{"kind": "nightmare_monthly_fame_unavailable", "error": e.Error()})
							}
						}
					}
					if proficiency567 && kind == 0 && id == 37 && selected != nil {
						if state, err := store.Proficiency567(context.Background(), selected.ID, proficiencyRules); err != nil {
							event(map[string]any{"kind": "proficiency_snapshot_error", "role": selected.ID, "error": err.Error()})
						} else if projected, err := gamewire.WithProficiencyExperience567(payload, state, proficiencyRules); err != nil {
							event(map[string]any{"kind": "proficiency_snapshot_error", "role": selected.ID, "error": err.Error()})
						} else {
							payload = projected
						}
					}
					if kind == 0 && id == 2 {
						var err error
						if gamewire.IsEntry565ActorBody(payload) {
							payload, err = gamewire.WithActorChannel565(payload, c.ServerID, c.ChannelID)
						} else {
							payload, err = gamewire.WithActorChannel(payload, c.ServerID, c.ChannelID)
						}
						if err != nil {
							return err
						}
						if selected != nil && gamewire.IsEntry565ActorDetail(payload) && binary.LittleEndian.Uint16(payload[257:]) == uint16(selected.ID) {
							if err = trial.applyCombat(tutorialSession, selected.ID, payload); err != nil {
								return err
							}
							if *guildStatsPreviewFlag && guildProgressRules != nil {
								guardianBuff, bonus, gErr := store.GuildFourStatBonus(context.Background(), "local-stage1", selected.ID, guildProgressRules, time.Now())
								if gErr == nil && bonus > 0 {
									patched, gErr := gamewire.WithGuildLegacyBaseStats567(payload, uint16(selected.ID), bonus)
									if gErr == nil {
										payload = patched
										event(map[string]any{"kind": "guild_stats_projected_567", "role": selected.ID, "guardian_buff": guardianBuff, "four_stat": bonus})
									} else {
										event(map[string]any{"kind": "guild_stats_preview_skipped", "error": gErr.Error()})
									}
								} else if gErr != nil {
									event(map[string]any{"kind": "guild_stats_preview_skipped", "error": gErr.Error()})
								}
							}
							if weekly.owner == selected.ID && len(weekly.rows) != 0 && !gamewire.SetActorConquestCounts565(payload, weekly.rows) {
								event(map[string]any{"kind": "conquest_inline_counts_skipped", "role": selected.ID})
							}
							if cn56 {
								flags, slotErr := store.EquipmentSlotFlags(context.Background(), selected.ID)
								if slotErr != nil {
									return slotErr
								}
								if err = gamewire.SetActorDetailEquipmentSlots565(payload, flags); err != nil {
									return err
								}
							}
							if oathRules != nil {
								choice, nodeErr := store.OathNode(context.Background(), selected.ID, oathRules, nil)
								if nodeErr != nil {
									return nodeErr
								}
								if *oathReinforceWire == "true" {
									state, e := store.ReadOathReinforce567(context.Background(), selected.ID)
									if e != nil {
										return e
									}
									if err = gamewire.SetActorDetailOathReinforce567(payload, choice, state); err != nil {
										return err
									}
								} else if err = gamewire.SetActorDetailOath565(payload, choice); err != nil {
									return err
								}
							}
						}
						// The expert-job write goes through the legacy basic layout.
						// The 56.5 178-byte blob does not have its fields mapped yet.
						if payload[0] == 0 && selected != nil && !gamewire.IsEntry565ActorBasic(payload) {
							state, err := store.ExpertJob(context.Background(), selected.ID)
							if err != nil {
								return err
							}
							payload, err = gamewire.WithExpertJob(payload, state)
							if err != nil {
								return err
							}
						}
						// Keep stored templates and all offset-based edits in the common
						// layout. Expand the profile only for the outbound 56.7 mode 0.
						if login567 && payload[0] == 0 {
							if selected != nil {
								name, nameErr := store.ExplorerName567(context.Background(), selected.ID)
								if nameErr == nil && len(name) > 0 {
									if projected, projectErr := gamewire.WithExplorerName567(payload, name); projectErr == nil {
										payload = projected
									}
								}
							}
							if selected != nil && tutorialSession != nil && tutorialSession.Active {
								payload, err = gamewire.DungeonVisibleAppearance565(payload)
								if err != nil {
									return err
								}
							} else {
								// Same slot predicate as the legacy C# Appearance
								// builder. Do not send stat-only worn rows in mode0.
								payload, err = gamewire.TownVisibleAppearance565(payload)
								if err != nil {
									return err
								}
							}
							// C# BuildAppearance writes the same actual fame to mode0 as
							// BuildStats writes to mode1. Mode0 follows many scene refreshes;
							// its formerly zero State[146] erased the visible fame.
							if selected != nil && fameByTemplate != nil && binary.LittleEndian.Uint16(payload[183:185]) == uint16(selected.ID) {
								items, e := store.Items(context.Background(), selected.ID)
								if e != nil {
									return e
								}
								xp, e := store.TotalExperience(context.Background(), selected.ID)
								if e != nil {
									return e
								}
								fame, _ := wornFameForRoleXP567(selected.ID, items, xp)
								payload, e = gamewire.WithActorBasicFame567(payload, uint16(selected.ID), fame)
								if e != nil {
									return e
								}
								event(map[string]any{"kind": "actor_basic_fame_projected", "role": selected.ID, "fame": fame})
							}
							artifactTown := selected != nil && townSession != nil && artifactTownReady567(selected.ID, townSession.Role.ID, townSession.Transient, len(deferredBirth) != 0, tutorialSession != nil && tutorialSession.Active) && artifactReturnReady567(selectorReturnPending, townActivationConfirmed, normalGate, landingPending, nextDungeon != nil)
							payload, err = artifactSession.project(payload, artifactTown)
							if err != nil {
								return err
							}
							if selected != nil && (weaponSkins567 || len(weaponImprintRules) > 0) && binary.LittleEndian.Uint16(payload[183:185]) == uint16(selected.ID) {
								items, itemErr := store.Items(context.Background(), selected.ID)
								if itemErr == nil {
									weapon, imprint, hasImprint := imprintVisualForWeapon567(items, pvfEquipment, weaponImprintRules)
									var skin uint32
									if weaponSkins567 {
										// Selected cosmetic is character state, not a physical
										// weapon. Removing slot12 must not clear its native
										// rendering ID, nor synthesize a physical weapon.
										state, e := store.WeaponSkins567(context.Background(), selected.ID, weaponSkinAllowed567(starter, pvfEquipment, *selected, currentSkillTrees))
										if e == nil {
											skin = state.Selected
										}
									}
									// The exact 56.7.15 mode0 reader consumes a native
									// weapon-skin template in common State[122:126].
									// Every previous mode0 packet sent zero (even the
									// actual successful/manual-unequip comparisons).
									// Preserve authoritative clone/weapon rows in the
									// dungeon; native skin ID wins on the actor setter.
									var projected []byte
									var projectErr error
									if !normalGate && (tutorialSession == nil || !tutorialSession.Active) {
										alias := verifiedWeaponSkinAlias567(weaponSkinAliases, skin, pvfEquipment)
										keepActual := hasImprint && gamewire.WeaponImprintTownCode567(imprint.Ticket) != 0 && preserveWeaponImprintVisual567(weapon, skin, pvfEquipment)
										projected, projectErr = gamewire.ProjectTownWeaponHybrid567(payload, uint16(selected.ID), weapon, skin, alias, keepActual)
										if projectErr == nil && skin != 0 {
											event(map[string]any{"kind": "town_weapon_skin_hybrid_projected", "role": selected.ID, "skin": skin, "alias": alias, "preserve_imprint_weapon": keepActual || alias != 0})
										}
									} else {
										projected, projectErr = gamewire.ProjectWeaponSingleVisualNative567(payload, uint16(selected.ID), weapon, 0, true)
									}
									if projectErr == nil {
										payload = projected
									}
									if weaponSkins567 {
										payload, err = gamewire.WithNativeWeaponSkinAppearance567(payload, uint16(selected.ID), skin)
										if err != nil {
											return err
										}
										event(map[string]any{"kind": "native_weapon_skin_state_projected", "role": selected.ID, "skin": skin})
									}
									if hasImprint && !normalGate && (tutorialSession == nil || !tutorialSession.Active) {
										// Current native reader consumes block[132] next to artifact form/type.
										// The helper validates the same real coupon used by the equipped weapon.
										if projected, e := gamewire.WithWeaponImprintTown567(payload, uint16(selected.ID), gamewire.WeaponImprintTownCode567(imprint.Ticket)); e == nil {
											payload = projected
											event(map[string]any{"kind": "town_weapon_imprint_projected", "role": selected.ID, "ticket": imprint.Ticket})
										}
									}
								}
							}
							payload, err = withStoredOath567(store, payload, oathSeason)
							if err != nil {
								return err
							}
							payload, err = withEmblems567(store, payload)
							if err != nil {
								return err
							}
							if selected != nil {
								payload, err = gamewire.WithOdyssey567(payload, *selected)
								if err != nil {
									return err
								}
							}
							if selected != nil && len(payload) >= 185 && binary.LittleEndian.Uint16(payload[183:185]) == uint16(selected.ID) {
								if expert, e := store.ProjectedExpertJob567(context.Background(), selected.ID); e == nil {
									if projected, e := gamewire.WithExpertJob567(payload, expert); e == nil {
										payload = projected
									} else {
										event(map[string]any{"kind": "expert_actor_projection_unavailable", "role": selected.ID, "error": e.Error()})
									}
								} else {
									event(map[string]any{"kind": "expert_actor_state_error", "role": selected.ID, "error": e.Error()})
								}
							}
							// Disguise is a session-only cosmetic, never physical equipment.
							if selected != nil && disguiseState.Role == selected.ID && len(payload) >= 185 && binary.LittleEndian.Uint16(payload[183:185]) == uint16(selected.ID) {
								var kind byte
								var form uint32
								if disguiseState.Active(selected.ID, time.Now()) && !normalGate && (tutorialSession == nil || !tutorialSession.Active) {
									kind, form = disguiseState.Kind, disguiseState.Form
								}
								payload, err = gamewire.WithDisguiseAppearance567(payload, uint16(selected.ID), kind, form)
								if err != nil {
									return err
								}
							}
							// N2 can otherwise clear the native shared town HUD percent.
							// Only the authenticated special-party waiting room, never combat.
							if actor := specialWaitingPartyActor567(c, raids, course, &conquest, &raid, &legion, solo.legions, selected, townSession, tutorialSession, normalGate); actor != 0 && len(payload) >= 185 && binary.LittleEndian.Uint16(payload[183:185]) == actor {
								payload, err = gamewire.WithTownPartyVitals567(payload, actor, 100)
								if err != nil {
									return err
								}
							}
							payload, err = gamewire.ActorBasic567(payload)
							if err != nil {
								return err
							}
							if selected != nil {
								until, derr := store.BlackDiamondUntil567(context.Background(), selected.ID)
								if derr == nil {
									if projected, derr := gamewire.WithBlackDiamondActor567(payload, uint16(selected.ID), until > time.Now().Unix()); derr == nil {
										payload = projected
									} else {
										event(map[string]any{"kind": "black_diamond_actor_projection_skipped", "error": derr.Error()})
									}
								}
							}
							if *guildMembershipPreviewFlag && selected != nil {
								identity, err := store.GuildActorIdentity(context.Background(), "local-stage1", selected.ID)
								if err == nil {
									patched, e := gamewire.ApplyGuildIdentityActor567(payload, uint16(selected.ID), gamewire.GuildIdentityCN{GuildID: identity.ID, Name: identity.Name, Mark: identity.Mark, Rank: identity.Rank})
									if e == nil {
										payload = patched
									} else {
										event(map[string]any{"kind": "guild_preview_actor_identity_skipped", "error": e.Error()})
									}
								} else {
									event(map[string]any{"kind": "guild_preview_actor_identity_skipped", "error": err.Error()})
								}
							}
						}
					}
					if kind == 0 && id == 13 && len(payload) >= 5 && payload[0] == 0 && selected != nil {
						level, err := store.InventoryExpansion(context.Background(), selected.ID)
						if err != nil {
							return err
						}
						payload = append([]byte(nil), payload...)
						binary.LittleEndian.PutUint16(payload[1:3], level<<3)
					}
					// Keep every response across role switches and repeated mutations.
					// The old name-only fixtures overwrote the previous role's entry.
					if login567 && *moodWire567 && selected != nil && kind == 0 && id == 2 && gamewire.IsEntry565ActorBasic(payload) && binary.LittleEndian.Uint16(payload[183:185]) == uint16(selected.ID) {
						state, e := store.Mood567(context.Background(), selected.ID, moodRules, nil)
						if e == nil {
							if projected, e := gamewire.WithMoodAppearance567(payload, uint16(selected.ID), state.Selected); e == nil {
								payload = projected
							} else {
								event(map[string]any{"kind": "mood_appearance_refused", "error": e.Error()})
							}
						}
					}
					sentSequence++
					fixture := fmt.Sprintf("%s-send-%06d-kind-%d-id-%d.bin", base, sentSequence, kind, id)
					if err := os.WriteFile(filepath.Join(*out, fixture), payload, 0600); err != nil {
						return err
					}
					var wire []byte
					body := payload
					packed := false
					if cn56 {
						var err error
						body, packed, err = gamewire.PackNotificationCN(kind, id, payload)
						if err != nil {
							return err
						}
					}
					if kind == 0 && id == 1 {
						// CHANNELINFO shares id1 with bootstrap but is not a
						// cryptoref command: 4B LE length + C000 inverse.
						wire = gamewire.ChannelInfo565Wire(payload)
					} else {
						var enc []byte
						enc, e = cryptoref.EncryptPayload(keys[:334], id, body)
						if e != nil {
							return e
						}
						if packed {
							wire = gamewire.PackedNotificationFrameCN(id, enc)
						} else {
							wire = gamewire.ServerFrame(kind, id, enc)
						}
					}
					e = writeGame(kind, id, payload, wire)
					if e == nil {
						if login567 && kind == 0 && (id == 23 || id == 30) {
							townActivationConfirmed = false
							weaponSkinLobby = weaponSkinLobby567{}
						}
						if login567 && kind == 1 && id == 19 && len(payload) >= 9 && payload[0] == 1 && (payload[1] == 3 || payload[8] == 3) {
							lastAppearanceGearChange = time.Now()
						}
						if kind == 0 && id == 23 && (len(payload) < 10 || binary.LittleEndian.Uint32(payload[6:]) != 255) {
							wornRefreshPending = true
							entryCombatRefreshPending = true
							wornFallbackAt = time.Now().Add(2500 * time.Millisecond)
						}
						if kind == 0 && (id == 30 || id == 23 && len(payload) >= 10 && binary.LittleEndian.Uint32(payload[6:]) == 255) {
							artifactSession.leaveTown()
							// C# defers town appearance until the run is actually over.
							// Cancel the previous town's fallback as soon as a dungeon starts.
							if login567 {
								wornFallbackAt = time.Time{}
								wornRefreshPending = false
								entryCombatRefreshPending = false
							}
						}
						if kind == 0 && id == 30 {

							// DNF-057:副本每个房间就绪(NOTI30)后同样补发一次穿戴列表,
							// 在客户端就绪后的第一条副本请求时发送;用户在副本内仍见箭头。
							dungeonWornRefreshPending = true
						}
						var roleID int64
						if selected != nil {
							roleID = selected.ID
						}
						event(map[string]any{"kind": "server_packet_sent", "sequence": sentSequence, "role": roleID, "type": kind, "command": id, "plain_bytes": len(payload), "packed": packed, "fixture": fixture})
					}
					return e
				}
				medicineTown := func() bool {
					return townSession != nil && !townSession.Transient && raid.roster.Key == 0 && raid.rule.Raid == 0 &&
						len(deferredBirth) == 0 && artifactReturnReady567(selectorReturnPending, townActivationConfirmed, normalGate, landingPending, nextDungeon != nil) &&
						(tutorialSession == nil || !tutorialSession.Active)
				}
				var oathClearRefreshRole int64
				recordOathClear := func(role characters.Role, kind, source uint32, difficulty byte, key string) {
					if !login567 || !adventureQueryEnabled567 || key == "" || oathSeason.InitialLevel(role.Level) == 0 {
						return
					}
					ctx := context.Background()
					items, err := store.Items(ctx, role.ID)
					if err != nil {
						event(map[string]any{"kind": "oath_clear_error", "error": err.Error()})
						return
					}
					fame, _ := wornFameForRole567(role.ID, items, role.Level)
					sourceType, xp := oathClearRules.Experience(kind, source, difficulty, role.Level, fame)
					if xp == 0 {
						return
					}
					now := time.Now()
					applied, err := store.CreditOathClear567(ctx, role.ID, kind, source, sourceType, xp, key, now)
					if err != nil {
						event(map[string]any{"kind": "oath_clear_error", "source": source, "error": err.Error()})
						return
					}
					if applied {
						state, err := store.OathProgress567(ctx, now)
						if err == nil {
							additionalAccountFame567.setXP(state.XP)
						}
						oathClearRefreshRole = role.ID
						event(map[string]any{"kind": "oath_clear_credited", "source": source, "source_type": sourceType, "xp": xp})
					}
				}
				var entryInventory entryInventorySyncCN
				refreshMaterials := func() error {
					if !cn56 || selected == nil {
						return nil
					}
					if sharedMaterialActive {
						rows, revision, e := store.SharedMaterialRows(context.Background(), selected.ID)
						if e != nil {
							return e
						}
						if len(rows) == 0 || materialRole == selected.ID && materialRevision == revision {
							return nil
						}
						body, e := gamewire.SharedMaterialSnapshot(rows)
						if e != nil {
							return e
						}
						if e = writePacket(0, 13, body); e != nil {
							return e
						}
						materialRole, materialRevision = selected.ID, revision
						return nil
					}
					balances, err := store.SharedMaterialsCN(context.Background(), selected.ID)
					if err != nil {
						return err
					}
					return entryInventory.sendMaterials(selected.ID, balances, writePacket)
				}
				send := func(kind byte, id uint16, payload []byte) error {
					if sharedMaterialActive && selected != nil && kind == 0 && id == 14 {
						normal, changed, e := gamewire.SplitSharedMaterialUpdate(payload)
						if e != nil {
							return e
						}
						if changed {
							if len(normal) > 0 {
								if e = writePacket(kind, id, normal); e != nil {
									return e
								}
							}
							rows, revision, e := store.SharedMaterialRows(context.Background(), selected.ID)
							if e != nil {
								return e
							}
							body, e := gamewire.SharedMaterialSnapshot(rows)
							if e != nil {
								return e
							}
							if e = writePacket(0, 13, body); e != nil {
								return e
							}
							materialRole, materialRevision = selected.ID, revision
							return nil
						}
					}

					mainList := cn56 && kind == 0 && (id == 13 || id == 14) && len(payload) >= 3 && payload[0] == 0
					if mainList && id == 14 && len(payload) == 3 && binary.LittleEndian.Uint16(payload[1:]) == 0 {
						return refreshMaterials()
					}
					if kind == 0 && id == 2 && selected != nil && medicineState.speedRole != 0 {
						payload = medicineState.detail(payload, selected.ID, medicineTown(), time.Now())
					}
					// Native APC bundle precedes the first room load; only explicit opt-in
					// and a frozen actual selection. Never install a fake ordinary-party member.
					if login567 && *aiCompanionWire567 && selected != nil && kind == 0 && id == 30 {
						aiCompanion.freeze(store, *selected, tutorialSession, starter, hotbar)
						if aiCompanion.owner == selected.ID && aiCompanion.scene == tutorialSession && !aiCompanion.deployed && aiCompanion.err == nil && len(aiCompanion.body) >= 4 && aiCompanion.body[3] > 0 {
							if e := writePacket(0, 1754, aiCompanion.selection); e != nil {
								return e
							}
							if e := writePacket(0, 1382, aiCompanion.body); e != nil {
								return e
							}
							if e := writePacket(0, 1879, gamewire.AITagDone567()); e != nil {
								return e
							}
							aiCompanion.deployed = true
						}
					}
					if err := writePacket(kind, id, payload); err != nil {
						return err
					}
					// The HUD is sourced from the same live guardian and persistent four-stat
					// state already projected into N2. Refresh only at native login/town/hall
					// boundaries; a trainer unlock does not rebuild the entire guild UI.
					if login567 && selected != nil && kind == 0 && id == 24 && (tutorialSession == nil || !tutorialSession.Active) && guildTrainerDungeon.run != "" {
						if e := guildTrainerDungeon.leave(selected.ID, writePacket); e != nil {
							return e
						}
					}
					if login567 && *guildStatsPreviewFlag && guildProgressRules != nil && selected != nil && kind == 0 &&
						(id == 124 || id == 24 || id == 1814 || (id == 283 && guildGuardianHUD.role == selected.ID)) {
						buff, _, gErr := store.GuildFourStatBonus(context.Background(), "local-stage1", selected.ID, guildProgressRules, time.Now())
						if gErr == nil {
							if err := guildGuardianHUD.sync(selected.ID, buff, id == 124 || id == 24, writePacket); err != nil {
								return err
							}
						} else {
							event(map[string]any{"kind": "guild_guardian_hud_error", "role": selected.ID, "error": gErr.Error()})
						}
					}
					if login567 && selected != nil && buffCatalog != nil && buffProjectionRebuilt567(kind, id, payload, selected.ID) {
						// Native actor and complete inventory snapshots can destroy
						// client-side buff registration objects. Re-publish the real
						// persisted registration after the enclosing refresh bundle,
						// even when its bytes and role have not changed.
						buffRole = 0
						buffDirty = true
					}
					if login567 && *aiCompanionWire567 && kind == 0 && id == 124 && selected != nil && aiLoginOwner != selected.ID {
						roles, e := store.AICompanionSelection567(context.Background(), selected.ID, nil)
						if e == nil {
							if e = writePacket(0, 1754, gamewire.AISelection567(roles)); e != nil {
								return e
							}
							aiLoginOwner = selected.ID
						} else {
							event(map[string]any{"kind": "ai_companion_selection_refused", "error": e.Error()})
						}
					}
					if login567 && *titleAchievementWire567 && kind == 0 && id == 124 && selected != nil && titleLoginOwner != selected.ID {
						rows, e := store.TitleAchievements567(context.Background(), selected.ID, titleAchievementRules)
						if e == nil {
							if len(rows) > 0 {
								body, e := gamewire.TitleAchievementSync567(rows)
								if e != nil {
									return e
								}
								if e = writePacket(0, 345, body); e != nil {
									return e
								}
							}
							titleLoginOwner = selected.ID
						} else {
							event(map[string]any{"kind": "title_achievement_sync_refused", "error": e.Error()})
						}
					}
					if login567 && *titleBookWire567 && kind == 0 && id == 124 && selected != nil && titleBookLoginOwner != selected.ID {
						rows, e := store.TitleBookItems567(context.Background(), selected.ID, titleBookRules)
						if e == nil {
							for cat := byte(0); cat < 5; cat++ {
								body, e := gamewire.TitleBookSync567(cat, rows)
								if e != nil {
									return e
								}
								if e = writePacket(0, 344, body); e != nil {
									return e
								}
							}
							titleBookLoginOwner = selected.ID
						} else {
							event(map[string]any{"kind": "title_book_sync_refused", "error": e.Error()})
						}
					}
					if login567 && *moodWire567 && kind == 0 && id == 124 && selected != nil && moodLoginOwner != selected.ID {
						state, e := store.Mood567(context.Background(), selected.ID, moodRules, nil)
						if e == nil {
							if e = writePacket(0, 1545, gamewire.MoodOwned567(state.Owned)); e != nil {
								return e
							}
							moodLoginOwner = selected.ID
						}
					}
					if login567 && *avatarPresetWire567 && kind == 0 && id == 124 && selected != nil && avatarPresetLoginOwner != selected.ID {
						if st, e := store.AvatarPreset567(context.Background(), selected.ID); e == nil {
							if body, e := avatarPresetSnapshot(store, selected.ID, st, nil); e == nil {
								if e = writePacket(0, 1585, body); e != nil {
									return e
								}
								avatarPresetLoginOwner = selected.ID
							}
						}
					}
					if login567 && *npcFavorWire567 && kind == 0 && id == 124 && selected != nil && npcFavorLoginOwner != selected.ID {
						rows, e := store.NPCFavor567(context.Background(), selected.ID, npcFavorRules)
						if e == nil {
							body, e := gamewire.NPCFavorSnapshot567(rows)
							if e == nil {
								if e = writePacket(0, 733, body); e != nil {
									return e
								}
								npcFavorLoginOwner = selected.ID
							}
						}
					}
					if mainList {
						return refreshMaterials()
					}
					if !cn56 || kind != 0 || id != 36 || selected == nil {
						return nil
					}
					growth, err := activeCreatureGrowth(store, selected.ID)
					if err != nil {
						event(map[string]any{"kind": "creature_growth_error", "role": selected.ID, "error": err.Error()})
						return nil
					}
					if len(growth) > 0 {
						return writePacket(0, 102, growth)
					}
					return nil
				}
				refreshDisguiseAppearance := func(reason string) bool {
					if selected == nil || !medicineTown() {
						return true
					}
					items, e := store.Items(context.Background(), selected.ID)
					if e != nil {
						activity.report("disguise-appearance", e)
						return false
					}
					appearance, e := gamewire.UserInfoBasic565WithEquipment(uint16(selected.ID), selected.Name, selected.Profession, selected.PackedGrowth(), selected.Level, validatedMigratedLooks(items))
					if e != nil {
						activity.report("disguise-appearance", e)
						return false
					}
					if send(0, 2, appearance) != nil {
						return false
					}
					event(map[string]any{"kind": reason, "role": selected.ID, "form": disguiseState.Form})
					return true
				}
				var seonSent byte
				refreshSeon := func(r characters.Role) bool {
					if !login567 || r.Mode == characters.CharacterModeOdyssey || r.Level < 110 || seonSent == 7 {
						return true
					}
					qs, err := store.Quests(context.Background(), r.ID, starter.Source.Checksum)
					if err != nil {
						event(map[string]any{"kind": "seon_permission_error", "role": r.ID, "error": err.Error()})
						return true
					}
					newGates := seonUnlockedGates(qs) &^ seonSent
					if newGates == 0 {
						return true
					}
					if send(0, 5, seonPermissions(newGates)) != nil {
						return false
					}
					seonSent |= newGates
					event(map[string]any{"kind": "seon_permissions_sent", "role": r.ID, "gates": seonSent})
					return true
				}
				rejectItem := func(command uint16, body []byte, message string) bool {
					if send(1, command, body) != nil {
						return false
					}
					notice, err := gamewire.SystemNotice(uint16(selected.ID), message)
					if err != nil {
						event(map[string]any{"kind": "item_use_notice_error", "error": err.Error()})
						return true
					}
					return send(0, 12, notice) == nil
				}
				sendCNAlarm := func() bool {
					if !cn56 || !cnMailReady || selected == nil {
						return true
					}
					p, err := mailboxCNAlarm(context.Background(), store, *selected)
					if err != nil {
						event(map[string]any{"kind": "mail_alarm_error", "role": selected.ID, "error": err.Error()})
						return true
					}
					count := 0
					if p.ID != 0 {
						count = int(binary.LittleEndian.Uint16(p.Body))
					}
					if mailAlarmRole == selected.ID && mailAlarmCount == count {
						return true
					}
					mailAlarmRole, mailAlarmCount = selected.ID, count
					return p.ID == 0 || send(p.Kind, p.ID, p.Body) == nil
				}
				devil := devilSession{store: store, send: send, log: event, alarm: sendCNAlarm, lookup: catalogItem}
				recoverCNMail := func(role int64) {
					sent, pending, err := store.MailOrderDrops(context.Background(), role, "")
					if sent > 0 || pending > 0 || err != nil {
						e := map[string]any{"kind": "order_mail_recovered", "role": role, "sent": sent, "pending": pending}
						if err != nil {
							e["error"] = err.Error()
						}
						event(e)
					}
				}
				sendRaid := func(packets []gamewire.RaidPacket) bool {
					if cn56 {
						packets = withSpecialWaitingPeer567(packets, specialWaitingPartyActor567(c, raids, course, &conquest, &raid, &legion, solo.legions, selected, townSession, tutorialSession, normalGate))
					}
					for _, packet := range packets {
						if send(packet.Kind, packet.ID, packet.Body) != nil {
							return false
						}
					}
					return true
				}
				sendConquestPanel := func(reason string) bool {
					if selected == nil || weekly.owner != selected.ID || len(weekly.rows) == 0 {
						return true
					}
					if !sendRaid(weekly.packets) {
						return false
					}
					event(map[string]any{"kind": "conquest_counts_sent", "reason": reason, "role": selected.ID, "counters": weekly.rows})
					return true
				}
				sendCombos := func(role characters.Role, trees [2][]gamewire.Skill) bool {
					packets, err := restoreCombosCN(store, role, starter, trees)
					if err != nil {
						event(map[string]any{"kind": "combo_restore_error", "role": role.ID, "error": err.Error()})
						return true
					}
					return sendRaid(packets)
				}
				sendOath := func(role int64, request []byte) bool {
					packets, err := oathNodePackets(store, oathRules, role, request)
					if *oathReinforceWire == "true" && err == nil {
						state, e := store.ReadOathReinforce567(context.Background(), role)
						if e != nil {
							err = e
						} else {
							for i, p := range packets {
								if p.Kind == 0 && p.ID == 2833 && len(p.Body) == 16 {
									packets[i] = gamewire.OathReinforceSnapshot567(binary.LittleEndian.Uint32(p.Body), state)
								}
							}
						}
					}

					if err != nil {
						event(map[string]any{"kind": "oath_node_error", "role": role, "error": err.Error()})
					}
					if request != nil && len(packets) > 0 && err == nil {
						event(map[string]any{"kind": "oath_node_selected", "role": role})
					}
					return sendRaid(packets)
				}
				sendArmory := func(role int64, items []characters.Item) bool {
					body, err := armory.snapshot(store, role, items, itemNames)
					if err != nil {
						event(map[string]any{"kind": "armory_snapshot_error", "role": role, "error": err.Error()})
						return false
					}
					return len(body) == 0 || send(0, 2610, body) == nil
				}
				installRaidScene := func(scene *tutorial.Session) {
					scene.Store, scene.Gameplay, scene.RandomOptions = store, &gameplay, &randomOptions
					tutorialSession = scene
					normalGate = true
					selectorReturnPending = false
					dungeonWornRefreshPending = false
				}
				clearSoloScene := func() {
					tutorialSession = nil
					normalGate, selectorReturnPending, dungeonWornRefreshPending = false, false, false
					autoCardAt = time.Time{}
				}
				legionCamp := func() []gamewire.RaidPacket {
					if tutorialSession == nil || !tutorialSession.Raid {
						return nil
					}
					run.nextAt = time.Time{}
					out := exitSolo(tutorialSession, townSession, false)
					clearSoloScene()
					return out
				}
				conquestRequest := func(id uint16, body []byte) bool {
					if selected == nil || townSession == nil || course == nil {
						return false
					}
					actor := uint16(selected.ID)
					now := time.Now()
					client := conquestClient{course: course, role: selected, town: townSession, key: gamewire.RaidKey(actor, byte(c.ServerID), byte(c.ChannelID)), names: itemNames, connection: base,
						blocked: nextDungeon != nil || selectorReturnPending || landingPending || len(deferredBirth) > 0 ||
							tutorialSession != nil && tutorialSession.Active && tutorialSession != conquest.scene}
					if id == 12 || id == 2285 || id == 0 && conquest.phase == conquestCountdown {
						items, err := store.Items(context.Background(), selected.ID)
						if err != nil {
							return send(0, 12, entryNotice(actor, err)) == nil
						}
						selected.Fame, _ = wornFameForRole567(selected.ID, items, selected.Level)
						townSession.Role.Fame = selected.Fame
					}
					before, firstReward, wasPaid := conquest.scene, conquest.result == nil, conquest.paid
					if id == 12 && conquest.key == 0 {
						if saved, e := resumedConquests.restore(now, client, &conquest); e != nil {
							return send(0, 12, entryNotice(actor, e)) == nil
						} else if len(saved) > 0 {
							return sendRaid(saved)
						}
					}
					var packets []gamewire.RaidPacket
					var err error
					switch id {
					case 0:
						packets, err = conquest.onTime(now, client)
					case 37:
						packets, err = conquest.loaded(now, client)
					case 39:
						packets, err = conquest.killed(now, client, conquestActor(body))
					default:
						packets, err = conquest.handle(now, client, id, body)
					}
					if err != nil {
						event(map[string]any{"kind": "conquest_rejected", "command": id, "role": selected.ID, "content": course.rule.Content, "phase": conquest.phase, "stage": conquest.stage, "error": err.Error()})
						if course.ember != nil && id == 2062 {
							return send(1, 2062, []byte{0, 1, 0}) == nil
						}
						if id == 0 && !conquest.timer().After(now) && !conquest.timer().IsZero() {
							return false
						}
						req, _ := gamewire.DecodeConquestCommand(id, body)
						if ack := gamewire.ConquestCommandResponse(id, req, 22); ack.ID != 0 && !sendRaid([]gamewire.RaidPacket{ack}) {
							return false
						}
						if id == 12 && send(1, 12, []byte{0, 22, 0}) != nil {
							return false
						}
						return send(0, 12, entryNotice(actor, err)) == nil
					}
					if conquest.scene != before {
						if conquest.scene == nil {
							clearSoloScene()
						} else {
							installRaidScene(conquest.scene)
							if questSession != nil {
								questSession.Role.FatigueUsed, questSession.Role.Fatigue = selected.FatigueUsed, selected.Fatigue
							}
							event(map[string]any{"kind": "conquest_scene", "content": course.rule.Content, "stage": conquest.stage, "run": conquest.run, "role": selected.ID, "map": conquest.scene.Room.ID, "dungeon": conquest.scene.Dungeon.ID, "maze": conquest.scene.Dungeon.MazeIndex})
						}
					}
					event(map[string]any{"kind": "conquest_handled", "command": id, "role": selected.ID, "content": course.rule.Content, "phase": conquest.phase, "stage": conquest.stage, "paid": conquest.paid, "packets": len(packets)})
					if !wasPaid && conquest.paid || firstReward && conquest.result != nil {
						loadConquestPanel(*selected, now)
						if !sendConquestPanel("run") {
							return false
						}
					}
					if !sendRaid(packets) {
						return false
					}
					if firstReward && conquest.result != nil {
						if course.worldBoss == nil {
							activity.groupClear(conquest.run, true, false, selected.Fame, uint32(course.rule.Content))
							if guildProgressRules != nil {
								_, e := store.RecordGuildClear(context.Background(), "local-stage1", selected.ID, guildProgressRules, "conquest", conquest.run, time.Now())
								if e != nil {
									event(map[string]any{"kind": "guild_clear_error", "error": e.Error()})
								}
							}
						}
						return sendCNAlarm()
					}
					return true
				}
				var refreshDirectSoloRewards func(string) bool
				legionRequest := func(id uint16, body []byte) bool {
					if selected == nil || townSession == nil || !townSession.Transient || !raids.allowTown(c.Type, townSession.Position.Town) {
						legion = legionSession{}
						return true
					}
					now := time.Now()
					role := *selected
					if id == 12 || id == 2043 || id == 2045 || id == 2062 {
						items, err := store.Items(context.Background(), role.ID)
						if err != nil {
							return send(0, 12, entryNotice(uint16(role.ID), err)) == nil
						}
						role.Fame, _ = wornFameForRole567(role.ID, items, role.Level)
						selected.Fame, townSession.Role.Fame = role.Fame, role.Fame
					}
					legion.server, legion.channel = byte(c.ServerID), byte(c.ChannelID)
					var refreshQuests bool
					var directRewardCommitted bool
					ops := legionOps{
						gate: func() bool {
							scene := tutorialSession
							if run.content != 107 || run.stage != 0 || run.owner != role.ID || scene == nil || !scene.Active || !scene.Loaded || scene.Role != role.ID || !scene.Raid || scene.Dungeon.ID != 100005112 || scene.Room.ID != 100016816 || scene.PlayerDead() {
								return false
							}
							// Validate the loaded role-selection room only. The native
							// roleselect actor owns the subsequent C39 and clear.
							return !scene.RaidRoomCleared
						},
						result: func() []characters.MailAttachment { return run.result },
						used: func(rule catalog.LegionSolo) (uint16, error) {
							return store.LegionEntryCount(context.Background(), role.ID, rule.Content, soloWeek(now, rule.Content))
						},
						enter: func(rule catalog.LegionSolo, d catalog.Dungeon, first bool) ([]gamewire.RaidPacket, error) {
							if role.Fame < rule.Fame || uint32(role.Level) < rule.Level {
								return nil, entryDenied(fmt.Sprintf("需要 %d 级、名望 %d，当前名望 %d。", rule.Level, rule.Fame, role.Fame))
							}
							if nextDungeon != nil || landingPending || selectorReturnPending || townSession.Position.Town != rule.Town ||
								tutorialSession != nil && tutorialSession.Active && (!tutorialSession.Raid || !tutorialSession.RaidRoomCleared) ||
								!first && (run.owner != role.ID || run.content != rule.Content || run.key == "") {
								return nil, entryDenied("请先完成当前地图。")
							}
							temp := raidSession{roster: gamewire.RaidRoster{Actor: uint16(role.ID)}}
							scene, out, err := temp.scene(d, townSession.Position)
							if err != nil {
								return nil, err
							}
							if first {
								updates, err := run.pay(now, townSession, selected, rule.Content, rule.Fatigue, nil, rule.EntryLimit, recovery.admission())
								if err != nil {
									return nil, err
								}
								out = append(updates, out...)
							}
							legion.configureLife(scene, rule, &run)
							scene.SetLegionMonsterBases(solo.legionHP)
							if tutorialSession != nil && tutorialSession.Raid {
								tutorialSession.Exit()
							}
							installRaidScene(scene)
							event(map[string]any{"kind": "legion_scene", "difficulty": rule.Difficulty, "role": role.ID, "content": rule.Content, "stage": run.stage, "dungeon": d.ID, "map": scene.Room.ID, "hp_multiplier": scene.LegionHPMultiplier(), "monsters": scene.LegionMonsterHP()})
							return out, nil
						},
						settle: func(rule catalog.LegionSolo) (bool, error) {
							if tutorialSession == nil || (!tutorialSession.RaidRoomCleared && !legion.venusExpertExit(rule)) || !tutorialSession.Raid || tutorialSession.Role != role.ID {
								return false, fmt.Errorf("unconfirmed legion clear")
							}
							earned, err := run.settle(now, townSession, rule.Content, rule.Limit, rule.RewardPool(solo.legionRewards[rule.Content]), login567)
							directRewardCommitted = login567 && err == nil && earned
							if err == nil && questSession != nil && questSession.Role.ID == role.ID {
								// The adventure and the quest each deduplicate by run key.
								// A weekly reward cap does not invalidate a real clear.
								refreshQuests, err = questSession.LegionCleared(rule.Content, rule.Difficulty, run.key)
							}
							if err == nil {
								activity.groupClear(run.key, false, true, role.Fame, uint32(rule.Content))
								recordOathClear(role, 3, uint32(rule.Content), rule.Difficulty, run.key)
								if guildProgressRules != nil {
									_, e := store.RecordGuildClear(context.Background(), "local-stage1", role.ID, guildProgressRules, "legion", run.key, time.Now())
									if e != nil {
										event(map[string]any{"kind": "guild_clear_error", "error": e.Error()})
									}
								}
								event(map[string]any{"kind": "legion_settled", "difficulty": rule.Difficulty, "role": role.ID, "content": rule.Content, "reward": earned, "quest_progress": refreshQuests})
							}
							return earned, err
						},
						camp: legionCamp,
						exit: func() []gamewire.RaidPacket { run = soloRun{}; return legionCamp() },
					}
					packets, err := recovery.handle(now, solo.legions, role, townSession, id, body, ops, &legion, &run, c.Type, starter.Source.Checksum)
					if err != nil {
						event(map[string]any{"kind": "legion_rejected", "command": id, "role": role.ID, "error": err.Error()})
						if id != 0 && id != 39 && send(1, id, []byte{0, 1}) != nil {
							return false
						}
						if id == 0 && !legion.readyAt.After(now) {
							legion.readyAt = time.Time{}
						}
						if id == 39 {
							legion.readyAt = time.Time{}
							run.nextAt = now.Add(5 * time.Second)
							err = entryDenied("本关结算暂时失败，5 秒后自动重试。")
						}
						return send(0, 12, entryNotice(uint16(role.ID), err)) == nil
					}
					event(map[string]any{"kind": "legion_handled", "command": id, "role": role.ID, "content": legion.content, "phase": legion.view.Phase, "step": legion.step, "retries": legion.view.Retries, "waiting_retry": legion.retryPending, "paid": legion.paid, "packets": len(packets)})
					if !sendRaid(packets) {
						return false
					}
					if directRewardCommitted && refreshDirectSoloRewards != nil && !refreshDirectSoloRewards("legion_settlement") {
						return false
					}
					if refreshQuests {
						updates, e := questSession.Refresh()
						if e != nil {
							event(map[string]any{"kind": "legion_quest_refresh_error", "role": role.ID, "error": e.Error()})
						}
						for _, update := range updates {
							if send(update.Kind, update.ID, update.Body) != nil {
								return false
							}
						}
					}
					return (id != 39 && id != 2294) || sendCNAlarm()
				}
				refreshOdysseyActor := func(inDungeon bool) bool {
					update, e := prepareAwakening(store, *selected, starter, gameplay, hotbar, actorDetailEntryBody)
					if e == nil {
						currentSkillTrees, actorDetailEntryBody = update.trees, update.baseline
						for _, p := range update.packets {
							if p.Kind == 0 && send(p.Kind, p.ID, p.Body) != nil {
								return false
							}
						}
						actorDetailRefreshed = true
					} else {
						event(map[string]any{"kind": "odyssey_actor_refresh_error", "error": e.Error()})
					}

					if e == nil && inDungeon {
						state := orderActor(uint16(selected.ID), 1)
						if send(state.Kind, state.ID, state.Body) != nil {
							return false
						}
					}
					return true
				}
				syncOdysseyTown := func() bool {
					ctx := context.Background()
					status, e := play.apply(ctx, selected, 0, true)
					if e != nil {
						event(map[string]any{"kind": "odyssey_town_error", "error": e.Error()})
						return false
					}
					for _, r := range []*characters.Role{&townSession.Role, &questSession.Role} {
						r.Level, r.Awakening, r.Mode, r.Options = selected.Level, selected.Awakening, selected.Mode, selected.Options
						r.Fatigue, r.FatigueUsed = selected.Fatigue, selected.FatigueUsed
					}
					if e = play.progress(*selected, send); e != nil {
						return false
					}
					if !refreshOdysseyActor(false) {
						return false
					}
					if status.Graduated {
						if body, e := gamewire.SystemNotice(uint16(selected.ID), "阿拉德奥德赛已毕业，角色已转为普通角色。请查收奖励邮件，剩余金币和银币仍可兑换。"); e == nil && send(0, 12, body) != nil {
							return false
						}
					}
					event(map[string]any{"kind": "odyssey_town", "role": selected.ID, "level": selected.Level, "graduated": status.Graduated, "mail": status.Mail})
					return sendCNAlarm()
				}
				arrive567 := func() bool {
					s := tutorialSession
					if !login567 || selected == nil || selected.Level != 1 || s == nil || s.Active || s.Normal || s.Graduated || s.Role != selected.ID || questSession == nil || townSession == nil || townSession.Transient {
						return true
					}
					ctx := context.Background()
					result, e := store.TutorialArrival567(ctx, selected.ID, &gameplay, &townSession.Position)
					if e != nil {
						event(map[string]any{"kind": "tutorial_arrival_error", "error": e.Error()})
						return false
					}
					s.Graduated = true
					selected.Level, townSession.Role.Level, questSession.Role.Level = result.Level, result.Level, result.Level
					xp, e := tutorialExperiencePacket(ctx, s, tutorialReturn{TutorialResult: result})
					if e != nil || send(0, 37, xp) != nil {
						return false
					}
					if selected.Mode == characters.CharacterModeOdyssey && journal567 != nil {
						if _, e = play.apply(ctx, selected, 0, true); e != nil || play.progress(*selected, send) != nil {
							return false
						}
					}
					packets, e := questSession.Refresh()
					if e != nil {
						return false
					}
					for _, p := range packets {
						if send(p.Kind, p.ID, p.Body) != nil {
							return false
						}
					}
					event(map[string]any{"kind": "tutorial_arrival", "role": selected.ID, "level": selected.Level})
					return true
				}
				primeTransitionAvatar567 := func(reason string) bool {
					if !login567 || selected == nil {
						return true
					}
					items, err := store.Items(context.Background(), selected.ID)
					if err != nil {
						return false
					}
					visual, err := gamewire.UserInfoBasic565WithEquipment(uint16(selected.ID), selected.Name, selected.Profession, selected.PackedGrowth(), selected.Level, validatedMigratedLooks(items))
					if err != nil {
						return false
					}
					visual, err = gamewire.DungeonVisibleAppearance565(visual)
					if err != nil || send(0, 2, visual) != nil {
						return false
					}
					event(map[string]any{"kind": "transition_avatar_primed", "role": selected.ID, "reason": reason})
					return true
				}
				resultReturnToTown := func(kind string) bool {
					// 按结果窗“返回城镇”(CMD72 {1,2,1},v70 用户实测可用)的既定推送把角色送回
					// 城镇落点:NOTI3 状态 + 落点(23/24)+ 任务状态刷新。调用方保证
					// selected/townSession/tutorialSession 非空。返回 false 表示连接已失效。
					if err := townSession.Validate(townSession.Position); err != nil {
						event(map[string]any{"kind": "result_return_rejected", "error": err.Error()})
						return true
					}
					if !primeTransitionAvatar567("before_result_return") {
						return false
					}
					state := binary.LittleEndian.AppendUint16([]byte{1}, uint16(selected.ID))
					state = append(state, 0)
					if send(0, 3, state) != nil {
						return false
					}
					for _, p := range townSession.Placement() {
						if send(p.Kind, p.ID, p.Body) != nil {
							return false
						}
					}
					tutorialSession.Active = false
					normalGate = false
					selectorReturnPending = true
					if !primeTransitionAvatar567("after_result_placement") {
						return false
					}
					if login567 && tutorialSession.Odyssey {
						if send(0, 36, gamewire.FatigueState(selected.FatigueUsed, selected.Fatigue)) != nil || !syncOdysseyTown() {
							return false
						}
						if inventory, e := mailInventory(context.Background(), store, selected.ID); e == nil && send(inventory.Kind, inventory.ID, inventory.Body) != nil {
							return false
						}
					}
					if questSession != nil {
						qp, err := questSession.Refresh()
						if err != nil {
							event(map[string]any{"kind": "result_quest_restore_error", "error": err.Error()})
						} else {
							for _, p := range qp {
								if send(p.Kind, p.ID, p.Body) != nil {
									return false
								}
							}
						}
					}
					event(map[string]any{"kind": kind, "role": selected.ID, "position": townSession.Position})
					return true
				}
				// The equipment section is a full snapshot, not an avatar delta.
				// Build it from every persisted space-3 item. Native row decoding
				// includes the previously omitted u16/u8 helpers (142/134 bytes).
				// Scene-ready triggers once; a committed avatar move forces a fresh
				// snapshot with current XP/skills. False means transport failure.
				refreshActorDetail := func(reason string, items []characters.Item, role int64, force bool) bool {
					if gamewire.IsEntry565ActorDetail(actorDetailEntryBody) {
						if len(actorDetailEntryBody) == 0 || (!force && actorDetailRefreshed) {
							return true
						}
						xp, err := store.TotalExperience(context.Background(), role)
						if err != nil {
							event(map[string]any{"kind": "actor_detail_refresh_error", "reason": reason, "role": role, "error": err.Error()})
							return true
						}
						body, err := equipmentDetailBody(actorDetailEntryBody, role, items, currentSkillTrees, xp)
						if err != nil {
							event(map[string]any{"kind": "actor_detail_refresh_error", "reason": reason, "role": role, "error": err.Error()})
							return true
						}
						// Refresh both native owners after an avatar transition, including
						// a dungeon actor that has just been recreated from the town actor.
						if cn56 && selected != nil && len(wornAvatarsFor(items)) != 0 {
							appearance, appearanceErr := gamewire.UserInfoBasic565WithEquipment(uint16(role), selected.Name, selected.Profession, selected.PackedGrowth(), selected.Level, validatedMigratedLooks(items))
							if appearanceErr != nil {
								event(map[string]any{"kind": "avatar_appearance_refresh_error", "reason": reason, "role": role, "error": appearanceErr.Error()})
								return true
							}
							if send(0, 2, appearance) != nil {
								return false
							}
						}
						if send(0, 2, body) != nil {
							return false
						}
						actorDetailRefreshed = true
						rows := int(body[gamewire.ActorDetail565EquipmentOffset])
						event(map[string]any{"kind": "actor_detail_refreshed", "reason": reason, "role": role, "layout": "56.5", "rows": rows, "equipment_rows": rows, "plain_bytes": len(body)})
						return true
					}
					if !avatarActorDetailRefresh || (!force && actorDetailRefreshed) || len(actorDetailEntryBody) == 0 {
						return true
					}
					rows := wornAvatarsFor(items)
					if !force && len(rows) == 0 {
						// Keep the accepted no-avatar entry path unchanged. Removing the
						// final avatar is force=true and MUST publish the now-empty slots.
						event(map[string]any{"kind": "actor_detail_refresh_skipped", "reason": reason, "why": "no worn avatar rows", "role": role})
						actorDetailRefreshed = true
						return true
					}
					xp, err := store.TotalExperience(context.Background(), role)
					if err != nil {
						event(map[string]any{"kind": "actor_detail_refresh_error", "reason": reason, "role": role, "error": err.Error()})
						return true
					}
					body, err := equipmentDetailBody(actorDetailEntryBody, role, items, currentSkillTrees, xp)
					if err != nil {
						// A partial snapshot would clear unrepresented equipment on the
						// client. Do not publish it and do not erase the saved items.
						event(map[string]any{"kind": "actor_detail_refresh_error", "reason": reason, "role": role, "error": err.Error()})
						return true
					}
					if send(0, 2, body) != nil {
						return false
					}
					actorDetailRefreshed = true
					event(map[string]any{"kind": "actor_detail_refreshed", "reason": reason, "role": role, "rows": len(rows), "equipment_rows": body[actorDetailEquipmentOffset], "plain_bytes": len(body)})
					return true
				}
				// refreshWorn 按当前数据库穿戴状态补发一次 NOTI14 空间3 列表(客户端
				// 14573fc40 分支 14573fe60:actor->vf1F58(slot) 取或建、vf378 直接登记到
				// 名望比较表 14f0d0120)。返回 false 表示连接已失效,调用方应退出。
				reapplyWeaponSkin567 := func(reason string) bool {
					if !weaponSkins567 || selected == nil {
						return true
					}
					state, err := store.WeaponSkins567(context.Background(), selected.ID, weaponSkinAllowed567(starter, pvfEquipment, *selected, currentSkillTrees))
					if err != nil {
						activity.report("weapon-skin-reapply", err)
						return true
					}
					for _, p := range weaponSkinReapplyPackets567(state) {
						if reason == "worn_refreshed_after_entry_timer" && p.ID == 1565 {
							// Timer fallback occurs before the client's real C35
							// town activation. Send selection state, not a fake
							// user-application reply on an unready weapon.
							continue
						}
						// The caller has already published the required actor/inventory
						// state. Rebuilding the whole actor again here resets the mode1
						// presentation and briefly removes the outfit.
						if send(p.Kind, p.ID, p.Body) != nil {
							return false
						}
						event(map[string]any{"kind": p.Name, "role": selected.ID, "reason": reason})
					}
					return true
				}
				// In the battle scene, publish real mode1 state first and the visible
				// model last. Do not re-register the entire town bag/equipment after
				// the model, which can reset the recreated scene actor.
				refreshDungeonVisual567 := func(reason string, detail bool) bool {
					if selected == nil || tutorialSession == nil || !tutorialSession.Active {
						return true
					}
					items, err := store.Items(context.Background(), selected.ID)
					if err != nil {
						return false
					}
					if detail {
						xp, err := store.TotalExperience(context.Background(), selected.ID)
						if err != nil {
							return false
						}
						body, err := equipmentDetailBody(actorDetailEntryBody, selected.ID, items, currentSkillTrees, xp)
						if err != nil {
							event(map[string]any{"kind": "dungeon_avatar_detail_error", "role": selected.ID, "error": err.Error()})
							return false
						}
						if send(0, 2, body) != nil {
							return false
						}
					}
					visual, err := gamewire.UserInfoBasic565WithEquipment(uint16(selected.ID), selected.Name, selected.Profession, selected.PackedGrowth(), selected.Level, validatedMigratedLooks(items))
					if err != nil || send(0, 2, visual) != nil {
						return false
					}
					event(map[string]any{"kind": "dungeon_avatar_visible_projected", "role": selected.ID, "reason": reason, "detail": detail, "map": tutorialSession.Room.ID})
					if detail && !reapplyWeaponSkin567(reason) {
						return false
					}
					return true
				}
				refreshWorn := func(reason string, extra map[string]any) bool {
					if selected == nil {
						return true
					}
					items, err := store.Items(context.Background(), selected.ID)
					if err != nil {
						event(map[string]any{"kind": "worn_refresh_error", "error": err.Error(), "reason": reason})
						return true
					}
					if cn56 {
						pets, petErr := creatureSnapshot(items)
						if petErr != nil {
							event(map[string]any{"kind": "creature_snapshot_error", "role": selected.ID, "error": petErr.Error()})
							return false
						}
						if len(pets) != 0 {
							if !sendRaid(pets) {
								return false
							}
							event(map[string]any{"kind": "creature_snapshot_sent", "role": selected.ID, "packets": len(pets)})
						}
					}
					if login567 {
						artifactSession.syncOutfit(pvfEquipment, *selected, items)
					}
					// Build all body objects before NOTI14 re-registers the comparison
					// table. Its space-3 branch cannot create missing avatar slots.
					if cn56 {
						for _, ap := range migratedAvatarPackets(items) {
							if send(ap.Kind, ap.ID, ap.Body) != nil {
								return false
							}
							event(map[string]any{"kind": ap.Name, "role": selected.ID, "plain_bytes": len(ap.Body)})
						}
					}
					if store.OddInventoryEnabled() {
						p, e := oddInventoryPacket567(items)
						if e != nil {
							event(map[string]any{"kind": "odd_inventory_snapshot_error", "role": selected.ID, "error": e.Error()})
						} else if send(p.Kind, p.ID, p.Body) != nil {
							return false
						}
					}
					if !refreshActorDetail(reason+"_actor_detail", items, selected.ID, cn56 && len(wornAvatarsFor(items)) != 0) {
						return false
					}
					if login567 && *legacyAppearanceWire567 && (reason == "worn_refreshed_after_town_activation" || reason == "worn_refreshed_after_entry_timer") {
						if value, known, e := store.CharacterDisplayEffect567(context.Background(), selected.ID); e == nil && known {
							body, _ := gamewire.DisplayEffectNotice567(uint16(selected.ID), value)
							if send(0, 343, body) != nil {
								return false
							}
						}
						if id, e := store.TitleAnimation567(context.Background(), selected.ID); e == nil && id != 0 {
							if send(1, 560, gamewire.TitleAnimationReply567(id)) != nil {
								return false
							}
						}
					}
					// 逐行判定行尾:空间 3 里如果有**已装备的时装**(物品表类型 ≤ 11),
					// 那条行是 224 字节而不是 212(见 spaceRowsFor)。以前这里写死
					// ItemList(3,…) 的纯 212,身上带时装时会让客户端把后面那条记录的
					// 字节当成块长度读走。
					worn := spaceRowsFor(items, 3)
					if login567 && actorDetailRefreshed {
						// Mode1 owns the pet instances and their computed comparison cache.
						// Do not replace them with duplicate generic N14 rows.
						worn = wornRowsAfterActorDetail567(items)
					}
					if len(worn) > 0 {
						if send(0, 14, gamewire.SpaceItemUpdate(3, worn)) != nil {
							return false
						}
						ev := map[string]any{"kind": reason, "role": selected.ID, "count": len(worn)}
						for k, v := range extra {
							ev[k] = v
						}
						event(ev)
					}
					// 56.5 first-entry path quarantines the legacy full-bag packet in
					// withInventory. Publish the authoritative main inventory (space 0:
					// gold row + every persisted bag row) at the same post-entry moment
					// the town actor and worn rows are refreshed. Without this the client
					// still treats its bag as empty, so the first CMD19 drag reports an
					// occupied slot as id=0 and can become a blind swap on the server.
					gold, goldErr := store.Gold(context.Background(), selected.ID)
					if goldErr != nil {
						event(map[string]any{"kind": "main_inventory_refresh_error", "role": selected.ID, "reason": reason, "error": goldErr.Error()})
						return true
					}
					bagRows := 0
					for _, item := range items {
						if item.Space == 0 {
							bagRows++
						}
					}
					snapshot := gamewire.MainInventorySnapshot(items, gold)
					if send(0, 13, snapshot) != nil {
						return false
					}
					// The town-ready callbacks and the entry timer can both fire.
					// Restore space 1 once per selection, not on every dungeon map.
					if avatarBagPending {
						bag := avatarInventorySnapshotCN(items)
						if send(bag.Kind, bag.ID, bag.Body) != nil {
							return false
						}
						if b := gamewire.AvatarSourcePositions(items, false); b != nil && send(0, 1437, b) != nil {
							return false
						}
						avatarBagPending = false
						event(map[string]any{"kind": "avatar_inventory_restored", "role": selected.ID, "reason": reason, "rows": binary.LittleEndian.Uint16(bag.Body[3:5]), "plain_bytes": len(bag.Body)})
					}
					if cn56 {
						growth, err := gamewire.CreatureGrowth(items)
						if err != nil || len(growth) > 0 && send(0, 102, growth) != nil {
							return false
						}
					}
					// N2833 is the native oath UI refresh, distinct from
					// the same 15 bytes in N2 mode1. The original C#
					// resends after the real worn/inventory registration.
					if login567 && oathRules != nil {
						if !sendOath(selected.ID, nil) {
							return false
						}
						event(map[string]any{"kind": "oath_ui_resynced_after_worn", "role": selected.ID, "reason": reason})
					}
					if !reapplyWeaponSkin567(reason) {
						return false
					}
					event(map[string]any{"kind": "main_inventory_refreshed", "role": selected.ID, "reason": reason, "bag_rows": bagRows, "gold": gold, "plain_bytes": len(snapshot)})
					return true
				}
				// 装备图鉴的"已登记"状态只来自服务端主动发的两条通知(客户端管理器
				// 唯一数据源,CMD2139 应答成功后也不会重新请包):
				//   NOTI1331 = 头部(日期/概要位图),头 u16 必须回当前角色号;
				//   NOTI2425 = 登记模板表 + 已登记组号表(决定格位点亮与"已登记数/
				//   需要数"计数),组号按当前 PVF 的 adventurecollection.cos 换算。
				// 关键顺序:必须在 CMD2139 应答(0x1440C6360)与 CMD1395 应答之前发出,
				// 因为客户端在这两个应答的处理里会立刻整窗重建格位;通知晚到的话,
				// 格位图标会被随后的局部刷新补上,但"(0/1)"这类计数会定格在重建时
				// 的旧值(2026-09-16 实测:格位有了、计数仍是 0/1)。
				syncStarShards567 := func(reason string) bool {
					if !login567 || selected == nil || !entryInventory.readShardsDue(time.Now(), reason != "town_poll") {
						return true
					}
					counts, common, err := store.StarShardSnapshotCounts567(context.Background(), selected.ID)
					if err != nil {
						event(map[string]any{"kind": "star_shard_sync_error", "error": err.Error()})
						return true
					}
					sent, err := entryInventory.sendShards(selected.ID, counts, common, send)
					if err != nil {
						return false
					}
					if sent {
						event(map[string]any{"kind": "star_shard_sync_567", "role": selected.ID, "reason": reason, "counts": counts, "common": common})
					}
					return true
				}
				refreshDirectSoloRewards = func(reason string) bool {
					if !login567 || selected == nil {
						return true
					}
					items, e := store.Items(context.Background(), selected.ID)
					if e != nil {
						return false
					}
					gold, e := store.Gold(context.Background(), selected.ID)
					if e != nil {
						return false
					}
					if send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
						return false
					}
					if e = refreshMaterials(); e != nil {
						return false
					}
					if eventInventoryActive {
						rows, rev, e := store.EventAccountInventory567(context.Background(), selected.ID)
						if e != nil {
							return false
						}
						b, e := eventInventorySnapshot567(rows)
						if e != nil || send(0, 13, b) != nil {
							return false
						}
						eventInvRole, eventInvRevision = selected.ID, rev
					}
					if !syncStarShards567(reason) {
						return false
					}
					event(map[string]any{"kind": "solo_direct_reward_refreshed", "role": selected.ID, "reason": reason})
					return true
				}
				adventureNotify := func(reason string) bool {
					if selected == nil {
						return true
					}
					if login567 {
						if adventureBooks567 == nil {
							return true
						}
						books, err := store.AdventureBooks567(context.Background(), selected.ID)
						if err != nil {
							event(map[string]any{"kind": "adventure_book_refresh_error", "error": err.Error()})
							return true
						}
						for i, book := range books {
							body, err := gamewire.AdventureCollectionQueryNotify(uint32(i), book.Items, book.Groups)
							if err != nil || send(0, 2425, body) != nil {
								return false
							}
						}
						return true
					}

					templates, err := store.AdventureRegisteredTemplates(context.Background(), selected.ID, starter.Source.Checksum)
					if err != nil {
						event(map[string]any{"kind": "adventure_collection_notify_error", "reason": reason, "error": err.Error()})
						return true
					}
					now := time.Now()
					date := uint32(now.Year())*10000 + uint32(now.Month())*100 + uint32(now.Day())
					body, err := gamewire.AdventureCollectionNotify(templates, uint16(selected.ID), date)
					if err != nil {
						event(map[string]any{"kind": "adventure_collection_notify_error", "reason": reason, "error": err.Error()})
						return true
					}
					groups := make([]uint32, 0, len(templates))
					for _, template := range templates {
						if index, ok := adventure.Group(1, template); ok {
							groups = append(groups, index)
						}
					}
					query, err := gamewire.AdventureCollectionQueryNotify(1, templates, groups)
					if err != nil {
						event(map[string]any{"kind": "adventure_collection_notify_error", "reason": reason, "error": err.Error()})
						return true
					}
					if send(0, 1331, body) != nil || send(0, 2425, query) != nil {
						return false
					}
					event(map[string]any{"kind": "adventure_collection_notify_sent", "role": selected.ID, "reason": reason, "templates": templates, "groups": groups, "plain_bytes": len(body) + len(query)})
					return true
				}
				// catalogItem / avatarTypeRow 都定义在 main 的作用域里(见上面与
				// itemclass.go):入口投递与城镇处理器必须用同一份"行尾 u32 要不要带"的判定。
				// saleValue 是出售单价:取物品自身的 [value];游戏目录查不到时(商店商品)
				// 回退到商店目录里同一份 PVF 记录的 [value],缺 [value] 时按与
				// gameplay.SaleValue 相同的既有口径退回 [price];两者都取不到才拒绝。
				saleValue := func(template uint32) (uint32, error) {
					if cn567 && template == catalog.ChampionshipTicket567 {
						// The ticket's scripted value exceeds its unlimited NPC cost.
						value, price, err := gameplay.ItemPrices(template)
						return min(value, price), err
					}
					if value, err := gameplay.SaleValue(template); err == nil && value > 0 {
						return value, nil
					}
					if row, ok := shops.ItemByTemplate(template); ok {
						if row.Value > 0 {
							return row.Value, nil
						}
						if row.Price > 0 {
							return row.Price, nil
						}
					}
					return 0, fmt.Errorf("item %d has no source [value]", template)
				}
				restoreDisplay := func() error {
					var body []byte
					var err error
					if login567 {
						var id int64
						if selected != nil {
							id = selected.ID
						}
						body, err = roleDisplayCN(context.Background(), store, id)
					} else {
						body, err = accountDisplayCN(context.Background(), store)
					}
					if err == nil {
						err = send(0, 2820, body)
					}
					if err != nil {
						event(map[string]any{"kind": "display_restore_error", "error": err.Error()})
					}
					return err
				}
				roster := func() error {
					if cn56 && restoreDisplay() != nil {
						return fmt.Errorf("account display restore failed")
					}
					rows, e := store.List(context.Background())
					if e != nil {
						return e
					}
					unlocks := make(map[int64]characters.ChannelUnlocks)
					for index := range rows {
						if err := refreshRoleFame567(rows[index].ID); err != nil {
							return err
						}
						items, err := store.Items(context.Background(), rows[index].ID)
						if err != nil {
							return err
						}
						rows[index].Worn = validatedMigratedLooks(items)
						if weaponSkins567 {
							skin, e := rosterWeaponSkinVisual567(store, starter, pvfEquipment, rows[index])
							if e == nil && skin != 0 {
								rows[index].Worn = gamewire.WeaponSkinRosterItems567(rows[index].Worn, skin)
								event(map[string]any{"kind": "roster_weapon_skin_projected", "role": rows[index].ID, "skin": skin})
							} else if e != nil {
								event(map[string]any{"kind": "roster_weapon_skin_projection_error", "role": rows[index].ID, "error": e.Error()})
							}
						}
						if login567 {
							v, known, e := store.CharacterDisplayEffect567(context.Background(), rows[index].ID)
							if e != nil {
								return e
							}
							rows[index].DisplayEffect567 = v
							rows[index].DisplayEffectKnown567 = known
						}
						if err := collectBoxes567.ensure(rows[index].ID); err != nil {
							return err
						}
						rows[index].Fame, _ = wornFameForRole567(rows[index].ID, items, rows[index].Level)
						if len(raids.types) > 0 {
							id := rows[index].ID
							quests, err := store.Quests(context.Background(), id, qc.Source.Checksum)
							if err != nil {
								return err
							}
							unlocks[id] = rosterChannelUnlocks(channelTownTable, quests)
						}
					}
					payload, e := encodeRoster(rows, unlocks)
					if e != nil {
						return e
					}
					if login567 {
						if e = syncUnboundCharacterPass567(store, activities.passes567, send, event); e != nil {
							return e
						}
					}
					if e = send(0, 2, payload); e != nil {
						return e
					}
					if mask := raids.conquestMask(rows); mask != nil {
						if e = send(0, 2711, mask); e != nil {
							return e
						}
					}
					if login567 {
						for _, r := range rows {
							if r.Mode == characters.CharacterModeOdyssey {
								account, err := gamewire.OdysseyAccount567(rows, time.Now())
								if err != nil {
									return err
								}
								if err = send(0, 2849, account); err != nil {
									return err
								}
								break
							}
						}
					}
					if login567 && *rosterBackgroundWire567 && selected == nil {
						background, e := store.RosterBackground567(context.Background(), "local-stage1", rosterBackgroundRules, nil, time.Now())
						if e != nil {
							event(map[string]any{"kind": "roster_background_restore_refused", "error": e.Error()})
						} else {
							body, e := gamewire.RosterBackgroundSnapshot567(background)
							if e != nil {
								return e
							}
							if e = send(0, 1759, body); e != nil {
								return e
							}
							rosterBackgroundReady = true
						}
					}
					if login567 && *renameWire567 {
						renameRoster = nil
						for _, r := range rows {
							renameRoster = append(renameRoster, r.ID)
						}
					}
					event(map[string]any{"kind": "character_list_sent", "count": len(rows), "plain_bytes": len(payload)})
					return nil
				}
				enterRole := func(r characters.Role) bool {
					skipGate = storySkipGate{}
					state, err := store.EnsureInitial(context.Background(), r, starter)
					if err != nil {
						event(map[string]any{"kind": "initial_state_error", "error": err.Error()})
						return false
					}
					r.TutorialFlags, err = store.TutorialFlags(context.Background(), r.ID, starter.Source.Checksum)
					if err != nil {
						event(map[string]any{"kind": "tutorial_flags_restore_error", "error": err.Error()})
						return false
					}
					play.done = nil
					play.dirty = false
					if login567 && state.BirthStage == "pending" && r.Level == 1 && tutorialArrived567(r.Profession, r.TutorialFlags) {
						prof, e := starter.Profession(r.Profession)
						if e != nil {
							return false
						}
						route, e := starter.TutorialFor(prof.Job, 0)
						if e != nil {
							return false
						}
						pos, e := store.LoadPosition(context.Background(), r.ID, starter.Source.Checksum, characters.Position{Town: route.Town, Area: route.Area, X: route.X, Y: route.Y})
						if e != nil {
							return false
						}
						result, e := store.TutorialArrival567(context.Background(), r.ID, &gameplay, &pos)
						if e != nil {
							event(map[string]any{"kind": "tutorial_arrival_error", "role": r.ID, "error": e.Error()})
							return false
						}
						state.BirthStage = "complete"
						r.Level = result.Level
						event(map[string]any{"kind": "tutorial_arrival_restored", "role": r.ID, "level": r.Level})
					}
					if login567 && r.Mode == characters.CharacterModeOdyssey && journal567 != nil {
						if state.BirthStage == "complete" && r.Level < 2 {
							result, e := store.TutorialArrival567(context.Background(), r.ID, &gameplay, nil)
							if e != nil {
								event(map[string]any{"kind": "odyssey_intro_error", "error": e.Error()})
								return false
							}
							r.Level = result.Level
						}
						status, e := play.apply(context.Background(), &r, 0, true)
						if e != nil {
							event(map[string]any{"kind": "odyssey_restore_error", "role": r.ID, "error": e.Error()})
							return false
						}
						event(map[string]any{"kind": "odyssey_restore", "role": r.ID, "level": r.Level, "graduated": status.Graduated, "clears": len(play.done), "mail": status.Mail})
					}
					if state.BirthStage == "complete" && r.Mode == characters.CharacterModeOrdinary && r.Level < 2 {
						restored, err := store.RestoreTutorialExperience(context.Background(), r.ID, &gameplay)
						if err != nil {
							event(map[string]any{"kind": "tutorial_experience_restore_error", "role": r.ID, "error": err.Error()})
							return false
						}
						r.Level = restored.Level
						event(map[string]any{"kind": "tutorial_experience_restored", "role": r.ID, "level": r.Level, "total": restored.Total, "granted": restored.Granted})
					}
					if login567 && state.BirthStage == "complete" && r.Mode == characters.CharacterModeOrdinary {
						repaired, changed, e := quest.RepairEarlyStory567(context.Background(), store, r, &qc, &starter, &gameplay)
						if e != nil {
							event(map[string]any{"kind": "early_story_handoff_restore_error", "role": r.ID, "error": e.Error()})
							return false
						}
						if changed {
							r = repaired
							event(map[string]any{"kind": "early_story_handoff_restored", "role": r.ID, "level": r.Level})
						}
					}
					var weiyangLanding characters.Position
					if *weiyangSelectOpt == "true" && c.Type == 69 {
						weiyangLanding, err = weiyangLanding567(channelTownTable, &wc, r, state.BirthStage == "complete")
						if err != nil {
							event(map[string]any{"kind": "weiyang_entry_rejected", "role": r.ID, "error": err.Error()})
							return send(1, 4, characters.Refusal()) == nil
						}
					}
					var raidLanding characters.Position
					if raids.enabled(c.Type) {
						raidLanding, err = raids.landing(context.Background(), store, r, state.BirthStage == "complete", c.Type)
						if err != nil {
							event(map[string]any{"kind": "raid_entry_rejected", "role": r.ID, "channel_type": c.Type, "error": err.Error()})
							return send(1, 4, characters.Refusal()) == nil
						}
					}
					if err = store.EnsureInitialEquipment(context.Background(), r, starter, gameplay); err != nil {
						event(map[string]any{"kind": "initial_equipment_error", "error": err.Error()})
						return false
					}
					state.RemainingSP, err = store.RemainingSkillPoints(context.Background(), r.ID, r.Level, gameplay)
					if err != nil {
						event(map[string]any{"kind": "skill_points_restore_error", "error": err.Error()})
						return false
					}
					layout, err := store.LoadSkillLayout(context.Background(), r.ID, starter.Source.Checksum)
					if err == nil {
						state.Learned, err = store.LoadLearnedSkills(context.Background(), r.ID, starter.Source.Checksum)
					}
					if err == nil {
						state.SkillOptions, err = store.LoadSkillOptions(context.Background(), r, starter.Source.Checksum)
					}
					if err == nil && cn56 {
						state.SkillCommands, err = store.SkillCommands(context.Background(), r.ID)
					}
					if err != nil {
						event(map[string]any{"kind": "skill_layout_restore_error", "error": err.Error()})
						return false
					}
					storyDigestLevel, err := store.StoryDigestForSelection(context.Background(), r.ID, login567)
					if err != nil {
						event(map[string]any{"kind": "story_digest_restore_error", "error": err.Error()})
						return false
					}
					uiGuides, err := store.UIGuides(context.Background(), r.ID)
					if err != nil {
						event(map[string]any{"kind": "ui_guide_restore_error", "error": err.Error()})
						return false
					}
					synopsisIDs, err := store.ReadSynopses(context.Background(), r.ID)
					if err != nil {
						event(map[string]any{"kind": "synopsis_restore_error", "error": err.Error()})
						return false
					}
					filteredSynopsisIDs := make([]int32, 0, len(synopsisIDs))
					for _, id := range synopsisIDs {
						if synopsisCatalog.Has(id) {
							filteredSynopsisIDs = append(filteredSynopsisIDs, id)
						}
					}
					plan, err := prepareEntryFor(c.ServerID, c.ChannelID, c.Type, r, state, starter, hotbar, layout)
					if err != nil {
						event(map[string]any{"kind": "select_rejected", "error": err.Error()})
						return false
					}
					// 角色信息包里的字段打标探针:点券/代币券/欢乐代币券/积分这几个余额
					// 客户端显示为 0,而"库存快照里补货币行"已实测无效(那几条行被当成
					// 装备/物品放进快捷栏),所以它们只可能来自角色信息包。把若干个零区里的
					// u32 分别填成互不相同的数字,进游戏看货币目录显示成哪个数即可定位。
					for _, probe := range wallet.UserInfo {
						for i := range plan {
							if plan[i].Name != probe.Packet {
								continue
							}
							if probe.Offset < 0 || probe.Offset+4 > len(plan[i].Body) {
								event(map[string]any{"kind": "wallet_probe_out_of_range", "packet": probe.Packet, "offset": probe.Offset, "bytes": len(plan[i].Body)})
								continue
							}
							binary.LittleEndian.PutUint32(plan[i].Body[probe.Offset:], probe.Amount)
							event(map[string]any{"kind": "wallet_probe", "packet": probe.Packet, "offset": probe.Offset, "amount": probe.Amount, "note": probe.Guess})
						}
					}
					if cn56 {
						cnMailReady, mailAlarmRole, mailAlarmCount = false, 0, -1
						recoverCNMail(r.ID)
						if err := func() error {
							if sharedMaterialActive {
								return nil
							}
							return store.ReconcileSharedMaterialsCN(context.Background(), r.ID)
						}(); err != nil {
							event(map[string]any{"kind": "shared_material_restore_error", "role": r.ID, "error": err.Error()})
							return false
						}
					}
					coins, err := store.NormalizeReviveCoins(context.Background(), r.ID)
					if err != nil {
						event(map[string]any{"kind": "revive_wallet_error", "role": r.ID, "error": err.Error()})
						return false
					}
					event(map[string]any{"kind": "revive_wallet_ready", "role": r.ID, "slot": 1, "coins": coins})
					if c := conquests[100]; c != nil && c.dream != nil {
						if _, err := store.RecoverDream567(context.Background(), r.ID, c.dream); err != nil {
							event(map[string]any{"kind": "dream_recovery_error", "error": err.Error()})
						}
					}
					if c := conquests[130]; c != nil && c.ember != nil {
						if n, err := store.RecoverEmber567(context.Background(), r.ID, c.ember); err != nil {
							event(map[string]any{"kind": "ember_recovery_error", "error": err.Error()})
						} else if n > 0 {
							event(map[string]any{"kind": "ember_recovered", "count": n})
						}
					}
					if login567 {
						if n, err := store.RecoverArbitrator567(context.Background(), r.ID); err != nil {
							event(map[string]any{"kind": "arbitrator_recovery_error", "error": err.Error()})
						} else if n > 0 {
							event(map[string]any{"kind": "arbitrator_recovered", "count": n})
						}
					}
					if login567 {
						if e := store.RestoreLegacyOath567(context.Background(), r.ID); e != nil {
							event(map[string]any{"kind": "legacy_season_restore_error", "role": r.ID, "error": e.Error()})
							return false
						}
					}
					if explorerWalletRules != nil {
						if e := store.RestoreExplorerWallet(context.Background(), r.ID, explorerWalletRules, time.Now()); e != nil {
							event(map[string]any{"kind": "explorer_wallet_restore_error", "role": r.ID, "error": e.Error()})
							return false
						}
						if e := store.RestoreExplorerRoster(context.Background(), r.ID); e != nil {
							event(map[string]any{"kind": "explorer_roster_restore_error", "role": r.ID, "error": e.Error()})
							return false
						}
						if e := store.RefreshExplorerWallet(context.Background(), r.ID, explorerWalletRules, time.Now()); e != nil {
							event(map[string]any{"kind": "explorer_wallet_sync_error", "role": r.ID, "error": e.Error()})
							return false
						}
					}
					if cashLimitRules != nil {
						if e := store.RestoreLegacyCashLimits(context.Background(), r.ID, cashLimitRules); e != nil {
							event(map[string]any{"kind": "cash_limit_restore_error", "role": r.ID, "error": e.Error()})
							return false
						}
					}
					eventInvRole = 0
					knightShieldSentRole = 0
					skySentRole = 0
					if eventExchangeRules != nil || skyRules567 != nil {
						if e := store.PrepareEventAccountInventory567(context.Background(), r.ID); e != nil {
							event(map[string]any{"kind": "event_inventory_restore_error", "error": e.Error()})
							return false
						}
					}
					// Migrate role-bound star shards before the initial inventory snapshot.
					if login567 {
						if _, e := store.StarShardCounts567(context.Background(), r.ID); e != nil {
							event(map[string]any{"kind": "star_shard_initial_migration_error", "error": e.Error()})
							return false
						}
					}
					materialRole = 0
					if knightShieldRules567 != nil && knightShieldRules567.Physical() && r.Profession == 12 {
						if _, e := store.KnightShieldState567(context.Background(), r.ID, knightShieldRules567); e != nil {
							event(map[string]any{"kind": "physical_shield_restore_rejected", "error": e.Error()})
						}
					}
					if sharedMaterialActive {
						if e := store.RestoreSharedMaterials(context.Background(), r.ID, catalogItem); e != nil {
							event(map[string]any{"kind": "shared_material_restore_error", "role": r.ID, "error": e.Error()})
							return false
						}
					}
					if cubeRules != nil {
						if e := store.RestoreCubeContract(context.Background(), r.ID, cubeRules); e != nil {
							event(map[string]any{"kind": "cube_contract_restore_error", "role": r.ID, "error": e.Error()})
							return false
						}
						cubeRole = 0
					}
					if store.OddInventoryEnabled() {
						restored, moved, e := store.RestoreMigratedOdds(context.Background(), r.ID)
						if e != nil {
							event(map[string]any{"kind": "odd_inventory_migration_error", "role": r.ID, "error": e.Error()})
						} else if restored+moved > 0 {
							event(map[string]any{"kind": "odd_inventory_migrated", "role": r.ID, "restored": restored, "relocated": moved})
						}
					}
					items, err := store.Items(context.Background(), r.ID)
					if err != nil {
						event(map[string]any{"kind": "inventory_restore_error", "error": err.Error()})
						return false
					}
					xp, err := store.TotalExperience(context.Background(), r.ID)
					if err != nil {
						event(map[string]any{"kind": "experience_restore_error", "error": err.Error()})
						return false
					}
					// 金库容量必须随 entrance 一起下发:客户端 0x146d87c50 用容量换算
					// 库存等级,缺这档时按等级 0 取名字表会越界(见 gamewire.PersonalVault)。
					vaultCapacity, vaultItems, vaultErr := store.Vault(context.Background(), r.ID)
					if vaultErr != nil {
						event(map[string]any{"kind": "vault_restore_error", "error": vaultErr.Error()})
						return false
					}
					plan = withInventory(plan, items, r.Level, xp, vaultContents{Capacity: vaultCapacity, Items: vaultItems}, state.RemainingSP)
					var unresolved []uint32
					if err := refreshRoleFame567(r.ID); err != nil {
						event(map[string]any{"kind": "role_fame_snapshot_error", "role": r.ID, "error": err.Error()})
						return false
					}
					if err := collectBoxes567.ensure(r.ID); err != nil {
						event(map[string]any{"kind": "collectbox_restore_error", "role": r.ID, "error": err.Error()})
						return false
					}
					r.Fame, unresolved = wornFameForRole567(r.ID, items, r.Level)
					stars, seasonFame := additionalAccountFame567.contributions(r.ID, r.Level)
					event(map[string]any{"kind": "equipment_fame", "role": r.ID, "fame": r.Fame, "unresolved": unresolved, "star_fame": stars, "season_fame": seasonFame, "collectbox_fame": collectBoxes567.roleFame(r.ID, time.Now())})
					plan, err = withSelectionStateSnapshots(plan, storyDigestLevel, filteredSynopsisIDs, uiGuides)
					if err != nil {
						event(map[string]any{"kind": "selection_state_snapshot_error", "error": err.Error()})
						return false
					}
					for i := range plan {
						if plan[i].Name == "actor_detail" && gamewire.IsEntry565ActorDetail(plan[i].Body) {
							if err = gamewire.SetActorDetailFame565(plan[i].Body, r.Fame); err != nil {
								event(map[string]any{"kind": "entry_fame_error", "role": r.ID, "error": err.Error()})
								return false
							}
						}
						if plan[i].Name != "actor_basic" {
							continue
						}
						if gamewire.IsEntry565ActorBasic(plan[i].Body) {
							// 56.5 carries worn items inside actor_basic (mode0) so the
							// native appearance table is populated before the actor is
							// created. Without rows the client falls back to the default
							// unarmed/profession look even though mode1 knows the gear.
							plan[i].Body, err = gamewire.AttachActorBasic565Equipment(plan[i].Body, validatedMigratedLooks(items))
							if err != nil {
								event(map[string]any{"kind": "appearance_restore_error", "error": err.Error()})
								return false
							}
							wornRows := 0
							for _, it := range items {
								if it.Space == 3 {
									wornRows++
								}
							}
							event(map[string]any{"kind": "actor_basic565_equipment_attached", "role": r.ID, "worn_rows": wornRows, "plain_bytes": len(plan[i].Body)})
						} else {
							plan[i].Body, err = gamewire.BasicWithEquipment(plan[i].Body, r.Name, items)
							if err != nil {
								event(map[string]any{"kind": "appearance_restore_error", "error": err.Error()})
								return false
							}
						}
					}
					profession, err := starter.Profession(r.Profession)
					if err != nil {
						return false
					}
					nextSkillTrees, err := skillTreesForRole(r, profession, state, hotbar, layout)
					if err != nil {
						event(map[string]any{"kind": "skill_layout_restore_error", "error": err.Error()})
						return false
					}
					route, err := starter.TutorialFor(profession.Job, 0)
					if err != nil {
						return false
					}
					position, err := store.LoadPosition(context.Background(), r.ID, starter.Source.Checksum, characters.Position{Town: route.Town, Area: route.Area, X: route.X, Y: route.Y})
					if err != nil {
						event(map[string]any{"kind": "world_restore_error", "error": err.Error()})
						return false
					}
					if state.BirthStage == "pending" {
						position = characters.Position{Town: route.Town, Area: route.Area, X: route.X, Y: route.Y}
					} else if login567 && dnlIsHomeTown(position.Town) {
						position = dnlLoginPosition(position)
						if err = store.SavePosition(context.Background(), r.ID, starter.Source.Checksum, position); err != nil {
							event(map[string]any{"kind": "dnl_login_redirect_error", "error": err.Error()})
							return false
						}
					} else if cn567 && position.Town == catalog.Destiny3Town {
						// An imported save can predate removal of the event town.
						position = rehome567(position, characters.Position{Town: route.Town, Area: route.Area, X: route.X, Y: route.Y})
					}
					village = dnlVisit{}
					townSession = &world.Session{Catalog: &wc, Store: store, Role: r, Position: position}
					if *weiyangSelectOpt == "true" && c.Type == 69 {
						position = weiyangLanding
						townSession.Position = position
						townSession.Transient = true
						event(map[string]any{"kind": "weiyang_entry_accepted", "role": r.ID, "town": position.Town, "area": position.Area})
					} else if raids.enabled(c.Type) {
						position = raidLanding
						townSession.Transient = true
						townSession.Position = position
						event(map[string]any{"kind": "raid_entry_accepted", "role": r.ID, "channel_type": c.Type, "town": position.Town, "area": position.Area})
					} else if state.BirthStage == "complete" {
						savedPosition := position
						projected := false
						channelType := uint32(c.Type)
						if channelTownTable == nil {
							event(map[string]any{"kind": "channel_town_projection_skipped", "role": r.ID, "channel_type": channelType, "reason": "table_unavailable"})
						} else if _, mapped := channelTownTable.Rooms[channelType]; !mapped {
							event(map[string]any{"kind": "channel_town_projection_skipped", "role": r.ID, "channel_type": channelType, "reason": "no_room_mapping"})
						} else {
							completed := map[uint32]bool{}
							var questErr error
							if _, ok := channelTownTable.UnlockQuest(channelType); ok {
								quests, qerr := store.Quests(context.Background(), r.ID, starter.Source.Checksum)
								if qerr != nil {
									questErr = qerr
								} else {
									for _, q := range quests {
										if q.Status == "completed" {
											completed[uint32(q.ID)] = true
										}
									}
								}
							}
							if questErr != nil {
								event(map[string]any{"kind": "channel_town_projection_skipped", "role": r.ID, "channel_type": channelType, "reason": "quest_source_error: " + questErr.Error()})
							} else {
								candidate, ok, reason := channelTownTable.ProjectPosition(savedPosition, channelType, r.Level, r.Growth, state.BirthStage == "complete", completed)
								if !ok {
									event(map[string]any{"kind": "channel_town_projection_skipped", "role": r.ID, "channel_type": channelType, "reason": reason})
								} else {
									townSession.Position = candidate
									if validateErr := townSession.Validate(candidate); validateErr != nil {
										event(map[string]any{"kind": "channel_town_projection_skipped", "role": r.ID, "channel_type": channelType, "reason": "invalid_landing: " + validateErr.Error()})
									} else {
										position = candidate
										townSession.Position = position
										if err = store.SavePosition(context.Background(), r.ID, starter.Source.Checksum, position); err != nil {
											event(map[string]any{"kind": "channel_town_position_save_error", "role": r.ID, "channel_type": channelType, "error": err.Error()})
											return false
										}
										event(map[string]any{"kind": "channel_town_projected", "role": r.ID, "channel_type": channelType, "town": position.Town, "area": position.Area, "x": position.X, "y": position.Y, "source": world.ChannelInfoTablePath})
										projected = true
									}
								}
							}
						}
						if !projected {
							townSession.Position = savedPosition
							position, err = townSession.ReloginPosition()
							if err != nil && channelTownTable != nil && channelTownTable.ContainsTown(savedPosition.Town) {
								if _, mapped := channelTownTable.Rooms[uint32(c.Type)]; !mapped {
									anchor := characters.Position{Town: route.Town, Area: route.Area, X: route.X, Y: route.Y}
									townSession.Position = anchor
									if recovered, recoverErr := townSession.ReloginPosition(); recoverErr == nil {
										position = recovered
										err = nil
										event(map[string]any{"kind": "channel_town_stale_position_recovered", "role": r.ID, "channel_type": uint32(c.Type), "saved_town": savedPosition.Town, "saved_area": savedPosition.Area, "anchor": anchor, "position": position})
									} else {
										townSession.Position = savedPosition
									}
								}
							}
							if err != nil {
								event(map[string]any{"kind": "relogin_position_error", "error": err.Error()})
								return false
							}
							townSession.Position = position
							if err = store.SavePosition(context.Background(), r.ID, starter.Source.Checksum, position); err != nil {
								event(map[string]any{"kind": "relogin_position_save_error", "error": err.Error()})
								return false
							}
							event(map[string]any{"kind": "relogin_seria_position", "position": position})
						}
					}
					if err = townSession.Validate(position); err != nil {
						event(map[string]any{"kind": "world_restore_error", "error": err.Error()})
						return false
					}
					if login567 && state.BirthStage == "complete" && *nativeNightmare567 == "true" {
						award, awardErr := nightmareSeriaMonthlyMail567(store, townSession, conquests[109], pvfArchive, upgradeTickets, time.Now())
						if awardErr != nil {
							event(map[string]any{"kind": "nightmare_monthly_mail_error", "role": r.ID, "error": awardErr.Error()})
						} else if award.Blocked || award.Delivered != 0 {
							event(map[string]any{"kind": "nightmare_monthly_mail_checked", "role": r.ID, "period": award.Period, "blocked_unverified_score": award.Blocked, "delivered": award.Delivered})
						}
					}
					gold, err := store.Gold(context.Background(), r.ID)
					if err != nil {
						return false
					}
					for j := range plan {
						switch plan[j].Name {
						case "actor_placement":
							plan[j].Body = gamewire.UserArea(uint16(r.ID), position.Town, position.Area, position.X, position.Y)
						case "area_actor_binding":
							plan[j].Body = gamewire.AreaUsers(uint16(r.ID), position.Town, position.Area, position.X, position.Y)
						case "inventory_restored":
							rows := []gamewire.ItemRecord{gamewire.GoldRecord(gold)}
							// 本地钱包(点券/积分这类只能由服务端给的余额)跟在金币行后面,
							// 行形状相同、只换格位;数值来自 server/configs/local-wallet.json。
							rows = append(rows, walletRows...)
							for _, i := range items {
								if i.Space == 0 {
									rows = append(rows, gamewire.StoredItemRecord(i))
								}
							}
							plan[j].Body = gamewire.ItemList(0, rows, true)
							expansion, err := store.InventoryExpansion(context.Background(), r.ID)
							if err != nil {
								return false
							}
							binary.LittleEndian.PutUint16(plan[j].Body[1:3], expansion<<3)
						}
					}
					questSession = &quest.Session{ExpertJobs: &experts, ExpertEnchant567: expertEnchant567Enabled, ExpertDisjoint567: expertDisjoint567Enabled, EarlyStory567: login567, EngravedChannel567: engravedObservationActive567 && c.Type == world.EngravedChannel567, Dungeons: &questDungeons, Catalog: &qc, Gameplay: &gameplay, Starter: &starter, Store: store, Role: r, World: townSession}
					deferredBirth = nil
					if state.BirthStage == "pending" {
						plan, deferredBirth, err = splitBirthEntry(plan, r, state, starter, hotbar)
						if err != nil {
							event(map[string]any{"kind": "birth_entry_error", "error": err.Error()})
							return false
						}
					}
					selected = &r
					disguiseState = activeDisguise567{}
					townActivationConfirmed = false
					weaponSkinLobby = weaponSkinLobby567{}
					// Entry actor mode0 is sent before the later session setup; never use
					// the previous role's or empty skill tree to validate this role's skin.
					currentSkillTrees = nextSkillTrees
					aiCompanion = aiCompanion567{}
					titleProgress = titleProgressSession567{}
					titleLoginOwner = 0
					titleBookLoginOwner = 0
					avatarPresetLoginOwner = 0
					moodLoginOwner = 0
					npcFavorLoginOwner = 0
					aiLoginOwner = 0
					materialRole = 0 // same-role re-entry also rebuilds the client inventory
					entryInventory = entryInventorySyncCN{}
					loadConquestPanel(r, time.Now())
					seonSent = 0
					artifactSession = artifactSession567{}
					if login567 {
						artifactSession.syncOutfit(pvfEquipment, r, items)
					}
					skillGuide = skillGuideSession{}
					loadEntryQuests := func(completedFirst bool) ([]quest.Packet, error) {
						if changed, settleErr := questSession.SettleAdventureCollection(); settleErr != nil {
							event(map[string]any{"kind": "quest_restore_error", "error": settleErr.Error()})
						} else if changed {
							event(map[string]any{"kind": "adventure_collection_quest_settled", "role": r.ID})
						}
						if completedFirst {
							return questSession.RefreshAfterStorySkip()
						}
						return questSession.Refresh()
					}
					actorDetailEntryBody, actorDetailRefreshed = nil, false
					for _, p := range plan {
						if p.Name == "actor_detail" {
							actorDetailEntryBody = append([]byte(nil), p.Body...)
							break
						}
					}
					restoreLate := false
					if shouldRestoreEntryQuests(len(deferredBirth), actorDetailEntryBody, state.BirthStage) {
						if cn56 && state.BirthStage == "complete" && *entryLimit == 0 {
							_, err = withEntryEquipmentCN(plan, r.ID, items, nextSkillTrees, xp)
							if err != nil {
								event(map[string]any{"kind": "entry_equipment_error", "role": r.ID, "error": err.Error()})
							} else {
								actorDetailRefreshed = true
							}
							guide, guideErr := skillGuideSnapshotCN(store, r.ID, state.SkillOptions)
							if guideErr != nil {
								event(map[string]any{"kind": "skill_guide_restore_error", "error": guideErr.Error()})
								return false
							}
							qp, questErr := loadEntryQuests(true)
							if questErr != nil {
								event(map[string]any{"kind": "quest_restore_error", "error": questErr.Error()})
								return false
							}
							plan, err = townEntryCN(plan, guide, qp)
							if err != nil {
								event(map[string]any{"kind": "town_entry_error", "error": err.Error()})
								return false
							}
						} else {
							restoreLate = true
						}
					}
					if cn56 && *entryLimit == 0 {
						vaultSession = vaultSessionCN{}
						plan, err = withVaultsCN(store, r.ID, plan, accountVaultRules != nil)
						if err != nil {
							event(map[string]any{"kind": "vault_restore_error", "error": err.Error()})
							return false
						}
					}
					// Mature 56.7 selection: original C# sends the actual
					// owned inventory, armory and saved guide state before
					// creating the town actor. Keep the older / birth paths.
					earlySelection := login567 && *entryLimit == 0 && state.BirthStage == "complete" && len(deferredBirth) == 0 && gamewire.IsEntry565ActorDetail(actorDetailEntryBody)
					var earlyReadState []entryPacket
					var earlySupplementalBags []entryPacket
					var lateUIGuide *entryPacket
					if earlySelection {
						plan, earlyReadState, err = deferSelectionReadState567(plan)
						if err != nil {
							event(map[string]any{"kind": "selection_early_state_error", "role": r.ID, "error": err.Error()})
							return false
						}
						plan, earlySupplementalBags, err = deferSelectionSupplementalInventory567(plan)
						if err != nil {
							event(map[string]any{"kind": "selection_early_inventory_error", "role": r.ID, "error": err.Error()})
							return false
						}
					} else {
						plan, lateUIGuide = deferSelectionUIGuide567(plan, login567 && armory != nil && *entryLimit == 0)
					}
					earlySelectionSent, earlyWeaponSkinSent := false, false
					skinFontSnapshotSent, skinCutsceneSnapshotSent, skinDecorationSnapshotSent, skinDisguiseSnapshotSent := false, false, false, false
					var actualWeaponRegisteredAt time.Time
					// The reference C# restores N2821 after mode 1, before town
					// initialization. Earlier mode-0/1 recreation must not clear
					// native per-character guide/option readiness.
					characterSettingsSent := false
					restoreCharacterSettings := func() bool {
						if !login567 || *entryLimit != 0 || characterSettingsSent {
							return true
						}
						groups, settingsErr := store.CharacterSettingsCN(context.Background(), r.ID)
						if settingsErr != nil {
							event(map[string]any{"kind": "character_settings_restore_error", "role": r.ID, "error": settingsErr.Error()})
							return false
						}
						settingsBody, settingsErr := gamewire.CharacterSettingsSnapshotCN(groups)
						if settingsErr != nil {
							event(map[string]any{"kind": "character_settings_restore_error", "role": r.ID, "error": settingsErr.Error()})
							return false
						}
						if send(0, 2821, settingsBody) != nil {
							return false
						}
						event(map[string]any{"kind": "character_settings_restored", "role": r.ID, "guide_count": len(groups[5])})
						characterSettingsSent = true
						return true
					}
					entryPlanSent := 0
					keyboardSent := false
					for _, p := range plan {
						if *skipAreaBinding && p.Name == "area_actor_binding" {
							event(map[string]any{"kind": "entry_packet_skipped", "name": p.Name, "command": p.ID, "reason": "diagnostic_skip_area_binding"})
							continue
						}
						if login567 && p.Name == "actor_basic" && *entryLimit == 0 {
							if earlySelection && !earlySelectionSent {
								// The reference selects creature identities before
								// bags and local actor construction. Keep the actual
								// combat pet (26) independent of its visual slot (33).
								if cn56 {
									pets, petErr := creatureSnapshot(items)
									if petErr != nil {
										event(map[string]any{"kind": "selection_pet_snapshot_error", "role": r.ID, "error": petErr.Error()})
										return false
									}
									if len(pets) > 0 && !sendRaid(pets) {
										return false
									}
									if len(pets) > 0 {
										event(map[string]any{"kind": "selection_creature_snapshot_early", "role": r.ID, "packets": len(pets)})
									}
								}
								for _, pkt := range matureSelectionBags567(items, gold) {
									if err = send(pkt.Kind, pkt.ID, pkt.Body); err != nil {
										return false
									}
									event(map[string]any{"kind": pkt.Name, "role": r.ID, "bytes": len(pkt.Body)})
								}
								for _, pkt := range earlySupplementalBags {
									if err = send(pkt.Kind, pkt.ID, pkt.Body); err != nil {
										return false
									}
									event(map[string]any{"kind": "selection_supplemental_inventory_early", "role": r.ID, "name": pkt.Name, "bytes": len(pkt.Body)})
								}
								if armory != nil && !sendArmory(r.ID, items) {
									return false
								}
								for _, pkt := range earlyReadState {
									if err = send(pkt.Kind, pkt.ID, pkt.Body); err != nil {
										return false
									}
									event(map[string]any{"kind": "entry_packet_sent", "name": pkt.Name, "command": pkt.ID, "plain_bytes": len(pkt.Body)})
								}
								if weaponSkins567 {
									state, skinErr := store.WeaponSkins567(context.Background(), r.ID, weaponSkinAllowed567(starter, pvfEquipment, r, currentSkillTrees))
									if skinErr != nil {
										activity.report("weapon-skin-snapshot", skinErr)
									} else if packets, skinErr := weaponSkinSnapshotPackets567(state); skinErr != nil {
										activity.report("weapon-skin-snapshot", skinErr)
									} else {
										for _, pkt := range packets {
											if send(pkt.Kind, pkt.ID, pkt.Body) != nil {
												return false
											}
										}
										earlyWeaponSkinSent = true
									}
								}
								earlySelectionSent = true
								event(map[string]any{"kind": "mature_selection_pre_actor_state_sent", "role": r.ID})
							}
							if frameSkinCatalog != nil {
								state, e := store.FrameSkins567(context.Background(), r.ID, frameSkinCatalog.Defaults, frameSkinCatalog.RaidDefault, frameSkinCatalog.Family)
								if e != nil {
									event(map[string]any{"kind": "frame_skin_restore_error", "role": r.ID, "error": e.Error()})
									return false
								}
								owned, e := gamewire.FrameSkinOwned567(state.Character, state.Account, state.Expiry)
								if e != nil {
									event(map[string]any{"kind": "frame_skin_restore_error", "role": r.ID, "error": e.Error()})
									return false
								}
								active, e := gamewire.FrameSkinSelected567(state.Selected, state.Raid)
								if e != nil {
									event(map[string]any{"kind": "frame_skin_restore_error", "role": r.ID, "error": e.Error()})
									return false
								}
								if send(0, 1545, owned) != nil || send(0, 1546, active) != nil {
									return false
								}
								event(map[string]any{"kind": "frame_skin_restored", "role": r.ID, "selected": state.Selected, "raid": state.Raid, "character_owned": len(state.Character), "account_owned": len(state.Account)})
							}
							// Restore each ordinary skin ownership page once before the
							// mature client actor is constructed. Keep proven weapon
							// skin/frames separate and do not reset selected appearances.
							if !skinCutsceneSnapshotSent && cutsceneEmoteCatalog != nil {
								skinState, e := store.CutsceneEmotes567(context.Background(), r.ID, cutsceneEmoteCatalog)
								if e == nil {
									pkts, pe := cutsceneEmoteSnapshotPackets567(skinState)
									if pe != nil {
										e = pe
									} else {
										for _, pkt := range pkts {
											if send(pkt.Kind, pkt.ID, pkt.Body) != nil {
												return false
											}
										}
										skinCutsceneSnapshotSent = true
										event(map[string]any{"kind": "cutscene_emote_skins_restored", "role": r.ID, "packets": len(pkts)})
									}
								}
								if e != nil {
									activity.report("cutscene-emote-snapshot", e)
								}
							}
							if !skinDecorationSnapshotSent && decorationSkinCatalog != nil {
								pkts, e := decorationSkinSnapshot567(store, r.ID, decorationSkinCatalog)
								if e != nil {
									activity.report("decoration-skin-snapshot", e)
								} else {
									for _, pkt := range pkts {
										if send(pkt.Kind, pkt.ID, pkt.Body) != nil {
											return false
										}
									}
									skinDecorationSnapshotSent = true
									event(map[string]any{"kind": "decoration_skins_restored", "role": r.ID, "packets": len(pkts)})
								}
							}
							if !skinDisguiseSnapshotSent && upgradeTickets != nil {
								pkt, e := disguiseToySnapshot567(store, r.ID, upgradeTickets)
								if e != nil {
									activity.report("disguise-skin-snapshot", e)
								} else {
									if send(pkt.Kind, pkt.ID, pkt.Body) != nil {
										return false
									}
									skinDisguiseSnapshotSent = true
									event(map[string]any{"kind": "disguise_skins_restored", "role": r.ID})
								}
							}
							if !skinFontSnapshotSent {
								pkts, e := fonts567.snapshot(store, r.ID)
								if e != nil {
									activity.report("font-snapshot", e)
								} else {
									for _, pkt := range pkts {
										if send(pkt.Kind, pkt.ID, pkt.Body) != nil {
											return false
										}
									}
									skinFontSnapshotSent = true
									event(map[string]any{"kind": "font_skins_restored", "role": r.ID, "packets": len(pkts)})
								}
							}
							packets, xpErr := storedOathEntry567(store, oathSeason, r.Level)
							if xpErr != nil {
								event(map[string]any{"kind": "oath_season_restore_error", "role": r.ID, "error": xpErr.Error()})
								return false
							}
							for _, pkt := range packets {
								if err = send(pkt.Kind, pkt.ID, pkt.Body); err != nil {
									return false
								}
							}
						}
						if cn56 && p.Kind == 1 && p.ID == 4 && *entryLimit == 0 {
							if restoreDisplay() != nil {
								return false
							}
						}
						if cn56 && !keyboardSent && *entryLimit == 0 && p.Kind == 0 && (p.ID == 124 || p.ID == 23) {
							if err := restoreHotkeysForVersionCN(context.Background(), store, r.ID, send, login567); err != nil {
								event(map[string]any{"kind": "hotkeys_restore_error", "role": r.ID, "error": err.Error()})
							}
							if login567 {
								if err := restoreQuickAuto567(context.Background(), store, r.ID, send); err != nil {
									event(map[string]any{"kind": "quick_auto_restore_error", "role": r.ID, "error": err.Error()})
								}
							}
							keyboardSent = true
						}
						if p.Kind == 0 && p.ID == 124 {
							if wait := matureSelectionHold567(actualWeaponRegisteredAt, time.Now(), matureSelectionWeaponRegistration567); wait > 0 {
								event(map[string]any{"kind": "selection_weapon_ui_barrier", "role": r.ID, "wait_ms": wait.Milliseconds()})
								time.Sleep(wait)
							}
						}
						if err = send(p.Kind, p.ID, p.Body); err != nil {
							return false
						}
						os.WriteFile(filepath.Join(*out, fmt.Sprintf("%s-entry-%s.bin", base, p.Name)), p.Body, 0600)
						event(map[string]any{"kind": "entry_packet_sent", "name": p.Name, "plain_bytes": len(p.Body), "command": p.ID})
						mode1SentAt := time.Now()
						if p.Name == "actor_detail" && !restoreCharacterSettings() {
							return false
						}
						if earlySelectionSent && p.Name == "actor_detail" {
							if weapon, ok := matureSelectionWeapon567(items); ok {
								if wait := matureSelectionHold567(mode1SentAt, time.Now(), matureSelectionActorRegistration567); wait > 0 {
									event(map[string]any{"kind": "selection_actor_registration_barrier", "role": r.ID, "wait_ms": wait.Milliseconds()})
									time.Sleep(wait)
								}
								if send(weapon.Kind, weapon.ID, weapon.Body) != nil {
									return false
								}
								actualWeaponRegisteredAt = time.Now()
								event(map[string]any{"kind": weapon.Name, "role": r.ID, "bytes": len(weapon.Body)})
							}
						}
						if login567 && *legacyAppearanceWire567 && *entryLimit == 0 && ((p.Kind == 1 && p.ID == 4) || (p.Kind == 0 && p.ID == 124)) {
							if id, e := store.TitleAnimation567(context.Background(), r.ID); e == nil && id != 0 {
								if send(1, 560, gamewire.TitleAnimationReply567(id)) != nil {
									return false
								}
							}
							if p.Kind == 0 && p.ID == 124 {
								if v, known, e := store.CharacterDisplayEffect567(context.Background(), r.ID); e == nil && known {
									n, _ := gamewire.DisplayEffectNotice567(uint16(r.ID), v)
									if send(0, 343, n) != nil {
										return false
									}
								}
							}
						}
						if p.Kind == 0 && p.ID == 124 && *entryLimit == 0 && !refreshSeon(r) {
							return false
						}
						if login567 && *skillSwitch567 && p.Name == "initial_skills" && *entryLimit == 0 {
							state, switchErr := restoreSkillSwitchCN(store, r, starter)
							if switchErr != nil {
								event(map[string]any{"kind": "skill_switch_restore_error", "role": r.ID, "error": switchErr.Error()})
							} else if len(state) != 0 && send(0, 2071, state) != nil {
								return false
							}
						}
						if cn56 && p.Name == "initial_skills" && *entryLimit == 0 && !sendCombos(r, nextSkillTrees) {
							return false
						}
						entryPlanSent++
						if *entryLimit > 0 && entryPlanSent >= *entryLimit {
							break
						}
						if *entryGap > 0 {
							time.Sleep(time.Duration(*entryGap) * time.Millisecond)
						}
					}
					if *entryLimit > 0 && entryPlanSent >= *entryLimit {
						event(map[string]any{"kind": "entry_prefix_only", "packets": entryPlanSent, "role": r.ID})
						return true
					}
					if !restoreCharacterSettings() {
						return false
					}
					if !sendConquestPanel("entry") {
						return false
					}
					if cn56 && !keyboardSent && *entryLimit == 0 {
						if err := restoreHotkeysForVersionCN(context.Background(), store, r.ID, send, login567); err != nil {
							event(map[string]any{"kind": "hotkeys_restore_error", "role": r.ID, "error": err.Error()})
						}
						if login567 {
							if err := restoreQuickAuto567(context.Background(), store, r.ID, send); err != nil {
								event(map[string]any{"kind": "quick_auto_restore_error", "role": r.ID, "error": err.Error()})
							}
						}
					}
					if !sendSelectionArmoryThenGuide567(func() bool {
						return armory == nil || ((earlySelectionSent || sendArmory(r.ID, items)) && sendOath(r.ID, nil))
					}, lateUIGuide, func(p entryPacket) bool {
						if err = send(p.Kind, p.ID, p.Body); err != nil {
							return false
						}
						os.WriteFile(filepath.Join(*out, fmt.Sprintf("%s-entry-%s.bin", base, p.Name)), p.Body, 0600)
						event(map[string]any{"kind": "entry_packet_sent", "name": p.Name, "plain_bytes": len(p.Body), "command": p.ID})
						return true
					}) {
						return false
					}
					if login567 && state.BirthStage == "complete" && *entryLimit == 0 && !townSession.Transient && position.Town == 38 {
						if err := village.enter(dnlEntryEnv(store, &r, send, event), position.Town, time.Now()); err != nil {
							event(map[string]any{"kind": "dnl_select_entry_error", "role": r.ID, "error": err.Error()})
						}
					}
					if !collectBoxes567.sync(r.ID, send, event) {
						return false
					}
					// Restore the saved expert module after the actor exists.
					expertState, expertErr := store.ExpertJob(context.Background(), r.ID)
					if login567 && expertErr == nil {
						expertState, expertErr = store.ProjectedExpertJob567(context.Background(), r.ID)
					}
					if expertErr != nil {
						return false
					}
					if expertState.Type != 0 {
						info, err := gamewire.ExpertJobInfo(expertState)
						if err != nil || send(0, 205, info) != nil {
							return false
						}
					}
					// 列表类型打标(已实测会闪退,配置默认留空):各列表有自己的记录形状,
					// 塞主背包形状的记录进去客户端直接崩,所以这段只在配置显式要求时才会发。
					for _, probe := range wallet.ListProbe {
						rows := []gamewire.ItemRecord{gamewire.CurrencyRecord(probe.Slot, 0, probe.Amount)}
						body := gamewire.ItemList(byte(probe.List), rows, false)
						if err = send(0, 13, body); err != nil {
							return false
						}
						event(map[string]any{"kind": "wallet_list_probe", "list": probe.List, "slot": probe.Slot, "amount": probe.Amount, "bytes": len(body)})
					}
					// 点券/代币券/欢乐代币券余额:NOTI53(见 gamewire.CeraBalance 的取证注释)。
					// 数值以数据库为准、初值来自配置(set_cera_v79.py 建列与写初值),
					// 这样界面显示的余额和购买时扣的是同一个数。
					cera, ceraErr := store.Cera(context.Background(), r.ID, wallet.Cera)
					if ceraErr != nil {
						event(map[string]any{"kind": "cera_read_failed", "error": ceraErr.Error()})
						return false
					}
					if err = send(0, 53, gamewire.CeraBalance(cera, wallet.Token, wallet.HappyToken)); err != nil {
						return false
					}
					event(map[string]any{"kind": "cera_balance_sent", "reason": "entry", "role": r.ID, "cera": cera, "token": wallet.Token, "happy_token": wallet.HappyToken})
					// CMD64 应答打标探针:按配置逐条当 kind=1/id=64 发,每条之间留 3 秒,
					// 客户端读到包尾会回报 CMD217(正文含命令号),用它对齐时间判定哪条形状错。
					for index, hexBody := range wallet.CeraShopAckProbe {
						body, decodeErr := hex.DecodeString(strings.TrimSpace(hexBody))
						if decodeErr != nil {
							event(map[string]any{"kind": "cerashop_ack_probe_bad_hex", "index": index, "error": decodeErr.Error()})
							continue
						}
						if index > 0 {
							time.Sleep(3 * time.Second)
						}
						if err = send(1, 64, body); err != nil {
							return false
						}
						event(map[string]any{"kind": "cerashop_ack_probe_sent", "index": index, "bytes": len(body)})
					}
					// NOTI64(通知 64)打标探针:同一条命令号的**通知**处理器是"公告/消息"形状。
					for index, hexBody := range wallet.CeraShopNoticeProbe {
						body, decodeErr := hex.DecodeString(strings.TrimSpace(hexBody))
						if decodeErr != nil {
							event(map[string]any{"kind": "cerashop_notice_probe_bad_hex", "index": index, "error": decodeErr.Error()})
							continue
						}
						if index > 0 {
							time.Sleep(3 * time.Second)
						}
						if err = send(0, 64, body); err != nil {
							return false
						}
						event(map[string]any{"kind": "cerashop_notice_probe_sent", "index": index, "bytes": len(body)})
					}
					selected = &r
					avatarBagPending = cn56
					// 装扮栏(空间 1)存货的投递放在进游戏之后(见 entry.go 里 avatarEntryDelivery 的注释):
					// 用主循环的定时器触发,不依赖 CMD63(它不是周期心跳)。
					avatarRowsAt = time.Time{}
					if avatarEntryDelivery || avatarCapacityDelivery {
						avatarRowsAt = time.Now().Add(avatarRowsDelay)
					}
					currentSkillTrees = nextSkillTrees
					buffRole = 0
					accountVaultSentRole = 0
					marriageSentRole = 0
					buffDirty = true
					lastSkill = skillReceipt{}
					destiny = nil
					trial = nil
					corridor = nil
					lastExit = recentDungeonExit{}
					rule := recruitment[c.Type]
					raid = raidSession{rule: rule, course: solo.raids[rule.Raid], routes: solo.modes[rule.Raid]}
					if judgment != nil && c.Type == judgment.Channel && rule.Raid == 15 {
						raid.judgment = judgment
					}
					disconnected()
					legion, run = legionSession{}, soloRun{}
					conquest = conquestSession{}
					tutorialSession, err = tutorial.New(starter, dungeons, r.Profession, uint16(r.ID))
					if err == nil {
						tutorialSession.Store = store
						tutorialSession.Role = r.ID
						tutorialSession.Gameplay = &gameplay
						tutorialSession.RandomOptions = &randomOptions
						tutorialSession.Run = fmt.Sprintf("%s-role-%d", base, r.ID)
						tutorialSession.FatigueLimit = r.Fatigue
						tutorialSession.FatigueUsed = r.FatigueUsed
						tutorialSession.OnClear = questSession.ClearMap
						// Persisted BirthStage=="complete" is written atomically
						// with tutorial_progress.complete=1. Such a role may enter
						// ordinary dungeons, but never restart the first tutorial.
						tutorialSession.Graduated = state.BirthStage == "complete"
						room, e := store.TutorialRoom(context.Background(), r.ID, starter.Source.Checksum)
						if e != nil {
							event(map[string]any{"kind": "tutorial_restore_error", "error": e.Error()})
							return false
						}
						if room != 0 {
							found := false
							for _, candidate := range tutorialSession.Dungeon.Rooms {
								if candidate.ID == room {
									tutorialSession.Room = candidate
									found = true
									break
								}
							}
							if !found {
								event(map[string]any{"kind": "tutorial_restore_error", "error": "stored room absent from source"})
								return false
							}
						}
					}
					if err != nil {
						event(map[string]any{"kind": "tutorial_prepare_error", "error": err.Error()})
					}
					if play.dirty {
						if err = play.progress(r, send); err != nil {
							event(map[string]any{"kind": "odyssey_progress_error", "error": err.Error()})
							return false
						}
					}
					event(map[string]any{"kind": "character_selected", "id": r.ID, "profession": r.Profession, "growth": r.Growth, "skills": len(state.Skills), "skill_tree_rows": [2]int{len(nextSkillTrees[0]), len(nextSkillTrees[1])}, "tutorial_graduated": tutorialSession != nil && tutorialSession.Graduated, "world_entry_complete": false})
					// NOTI108: after character selection the official client expects the
					// active-event list. Event-gated legion/raid channels only open when
					// their [open event] / ENABLE_CHANNEL_TAB_EVENT_ID is listed here.
					// A stored 4171 profile is not a request for an event window.
					// Destiny's N2047 belongs to its own request/return handlers.
					if cn56 {
						megaphone.join(&localChat)
					}
					openEvents := channelOpenEvents565(dirConfig.Script())
					if cn56 && len(danjinBonuses) > 0 && upgradeTickets != nil {
						openEvents = danjinOpenEvents(openEvents)
					}
					if raids.allowTown(c.Type, catalog.PrimevalRoadTown) {
						openEvents = roadTownEvents(road, openEvents)
					}
					if (!cn567 || c.Type == 22) && raids.allowTown(c.Type, catalog.Destiny3Town) {
						openEvents = destiny3TownEvents(destiny3Enabled, openEvents)
					}
					openEvents = raid.pickerEvents565(c.Type, openEvents)
					openEvents, calendar := activities.loginList(c.Type, openEvents)
					if c.Type == 22 && cloister.Current(time.Now()) != nil {
						openEvents = cloisterEvents(openEvents)
					}
					if len(openEvents) > 0 {
						payload108, buildErr := gamewire.CalendarEvents565(openEvents, calendar)
						if buildErr != nil {
							event(map[string]any{"kind": "active_events_108_build_error", "error": buildErr.Error()})
						} else if sendErr := send(0, 108, payload108); sendErr != nil {
							event(map[string]any{"kind": "active_events_108_send_error", "error": sendErr.Error()})
						} else {
							event(map[string]any{"kind": "active_events_108_sent", "ids": openEvents, "count": len(openEvents), "plain_bytes": len(payload108)})
							if cn567 && syncUnboundCharacterPass567(store, activities.passes567, send, event) != nil {
								return false
							}
							if c.Type == 22 && cloister.Current(time.Now()) != nil {
								p, err := cloisterProfilePacket(cloister, store, r.ID, time.Now(), nil)
								if err != nil {
									event(map[string]any{"kind": "cloister_profile_error", "error": err.Error()})
								} else if send(p.Kind, p.ID, p.Body) != nil {
									return false
								} else {
									event(map[string]any{"kind": "cloister_profile", "role": r.ID, "week": binary.LittleEndian.Uint16(p.Body)})
								}
							}
							if cn567 && c.Type == 22 && destiny3Config != nil && !destiny3Config.syncGrowth(store, r.ID, time.Now(), send, event) {
								return false
							}
							activity.login(activities, store, r, c.Type, road, send, event)
							if cn567 && c.Type == 22 {
								activity.claimAscension567(qc.Source.Checksum)
								if !login567 || frameSkinCatalog == nil {
									frames, frameErr := odysseyFrameSnapshot(store, r.ID)
									if frameErr != nil {
										activity.report("odyssey-frame", frameErr)
									}
									for _, p := range frames {
										if send(p.Kind, p.ID, p.Body) != nil {
											return false
										}
									}
								}
								// A role's weapon skin archive is separate from fonts,
								// frame selections and actual worn equipment.
								if weaponSkins567 && !earlyWeaponSkinSent {
									state, skinErr := store.WeaponSkins567(context.Background(), r.ID, weaponSkinAllowed567(starter, pvfEquipment, r, currentSkillTrees))
									if skinErr != nil {
										activity.report("weapon-skin-snapshot", skinErr)
									} else if skins, skinErr := weaponSkinEntryPackets567(state); skinErr != nil {
										activity.report("weapon-skin-snapshot", skinErr)
									} else {
										for _, p := range skins {
											if send(p.Kind, p.ID, p.Body) != nil {
												return false
											}
										}
									}
								}
								if !skinFontSnapshotSent {
									savedFonts, err := fonts567.snapshot(store, r.ID)
									if err != nil {
										activity.report("font-snapshot", err)
									} else {
										for _, p := range savedFonts {
											if send(p.Kind, p.ID, p.Body) != nil {
												return false
											}
										}
										skinFontSnapshotSent = true
									}
								}
							}
						}
					}
					if cn56 {
						if err := sendShopContracts(store, r.ID, send); err != nil {
							event(map[string]any{"kind": "contract_restore_error", "error": err.Error()})
							return false
						}
					}
					if season567 != nil && season567.devil != nil && !devil.refresh(r.ID, true) {
						return false
					}
					// CN town entry already delivered quests before world initialization.
					if restoreLate {
						qp, err := loadEntryQuests(false)
						if err != nil {
							event(map[string]any{"kind": "quest_restore_error", "error": err.Error()})
							return false
						}
						for _, p := range qp {
							if send(p.Kind, p.ID, p.Body) != nil {
								return false
							}
							event(map[string]any{"kind": p.Name, "command": p.ID, "plain_bytes": len(p.Body)})
						}
					}
					// Full native fame lookup is published once on each real character
					// entry, incl ordinary towns and special recruitment. No scene admission
					// or disabled difficulty is changed by this UI projection.
					if login567 && len(dungeonFameSnapshot567) > 0 {
						if send(0, 2399, dungeonFameSnapshot567) != nil {
							return false
						}
						event(map[string]any{"kind": "dungeon_fame_lookup_restored", "role": r.ID, "rows": binary.LittleEndian.Uint32(dungeonFameSnapshot567), "bytes": len(dungeonFameSnapshot567)})
					}
					// RaidVoteCn115.EncodeCharacterReady, once per selection, after
					// the character has been placed in the special channel town.
					if cn56 && raid.rule.Raid != 0 && raids.enabled(c.Type) && townSession != nil && townSession.Transient && raids.allowTown(c.Type, townSession.Position.Town) {
						if send(0, 1220, []byte{0}) != nil {
							return false
						}
						event(map[string]any{"kind": "raid_character_ready", "channel_type": c.Type, "raid": raid.rule.Raid, "role": r.ID, "area": townSession.Position.Area})
					}
					if course != nil && raids.enabled(c.Type) && townSession != nil && townSession.Transient {
						if course.nightmareNative {
							score, scoreErr := nightmareTownScore567(store, r.ID, course.rule, time.Now())
							if scoreErr != nil {
								event(map[string]any{"kind": "nightmare_town_score_error", "role": r.ID, "error": scoreErr.Error()})
								return false
							}
							if send(score.Kind, score.ID, score.Body) != nil {
								return false
							}
							event(map[string]any{"kind": score.Name, "role": r.ID, "bytes": len(score.Body)})
							if len(dungeonFameSnapshot567) == 0 {
								ids := []uint32{course.rule.CounterDungeon}
								for _, stage := range course.rule.Stages {
									ids = append(ids, stage.DungeonID)
								}
								b, err := gamewire.NightmareRequiredFame(course.rule.Fame, ids)
								if err != nil || send(0, 2399, b) != nil {
									return false
								}
							}
						}
						client := conquestClient{course: course, role: selected, town: townSession, key: gamewire.RaidKey(uint16(r.ID), byte(c.ServerID), byte(c.ChannelID)), names: itemNames}
						if course.worldBoss != nil {
							if _, err := store.DeliverWorldBossRoleMail(context.Background(), course.worldBoss, r.ID, time.Now()); err != nil {
								return false
							}
							v, err := conquest.worldBossView(time.Now(), client, true)
							if err != nil || !sendRaid(v) {
								return false
							}
						}
						packets, e := resumedConquests.restore(time.Now(), client, &conquest)
						if e != nil {
							event(map[string]any{"kind": "conquest_resume_error", "role": r.ID, "error": e.Error()})
						} else if len(packets) > 0 {
							if !sendRaid(packets) {
								return false
							}
							event(map[string]any{"kind": "conquest_resumed", "role": r.ID, "stage": conquest.stage, "content": course.rule.Content})
						}
					}
					if cn56 && c.Type != world.AuctionRoomChannel567 && course == nil && raid.rule.Raid == 0 && raids.enabled(c.Type) && townSession != nil && townSession.Transient && raids.allowTown(c.Type, townSession.Position.Town) {
						legion.server, legion.channel = byte(c.ServerID), byte(c.ChannelID)
						packets, e := recovery.restore(time.Now(), solo.legions, *selected, townSession, &legion, &run, c.Type, starter.Source.Checksum)
						if e != nil {
							event(map[string]any{"kind": "legion_resume_error", "role": r.ID, "error": e.Error()})
						} else if len(packets) != 0 && !sendRaid(packets) {
							return false
						}
					}
					return true
				}
				clearSelectionState := func() {
					guildMembership = guildMembershipPreview{}
					activity.stop()
					medicineState = medicineSession{}
					danjinJars = danjinJarSession{}
					megaphone.leave()
					destiny = nil
					trial = nil
					corridor = nil
					skillGuide = skillGuideSession{}
					lastExit = recentDungeonExit{}
					raid = raidSession{}
					disconnected()
					legion, run = legionSession{}, soloRun{}
					conquest = conquestSession{}
					skipGate = storySkipGate{}
					selected = nil
					disguiseState = activeDisguise567{}
					aiCompanion = aiCompanion567{}
					titleProgress = titleProgressSession567{}
					titleLoginOwner = 0
					titleBookLoginOwner = 0
					avatarPresetLoginOwner = 0
					moodLoginOwner = 0
					npcFavorLoginOwner = 0
					aiLoginOwner = 0
					weekly = conquestPanel{}
					artifactSession = artifactSession567{}
					currentSkillTrees = [2][]gamewire.Skill{}
					tutorialSession = nil
					townSession = nil
					training = trainingGate{}
					questSession = nil
					deferredBirth = nil
					normalGate = false
					landingPending = false
					selectorReturnPending = false
					nextDungeon = nil
					nextDungeonAt = time.Time{}
					wornFallbackAt = time.Time{}
					avatarRowsAt = time.Time{}
					avatarBagPending = false
					actorDetailEntryBody = nil
					actorDetailRefreshed = false
					entryCombatRefreshPending = false
					wornRefreshPending = false
				}
				crossOdyssey := func(cmd uint16, plain []byte) bool {
					if selected.Mode != characters.CharacterModeOdyssey || !tutorialSession.Active || journal567 == nil {
						return cmd != 2062 || send(1, 2062, make([]byte, 16)) == nil
					}
					id, e := play.next(tutorialSession, cmd, plain, selected.Level)
					var next *tutorial.Session
					var packets []tutorial.Packet
					if e == nil {
						request := make([]byte, 32)
						binary.LittleEndian.PutUint32(request, id)
						request[9], request[10] = 255, 255
						next, e = play.scene(selected, questSession, request, base)
						if e == nil {
							next.RandomOptions = &randomOptions
							packets, e = next.Start()
						}
					}
					if e != nil {
						event(map[string]any{"kind": "odyssey_next_rejected", "role": selected.ID, "error": e.Error(), "dungeon": id})
						if cmd == 2062 && send(1, 2062, make([]byte, 16)) != nil {
							return false
						}
						if send(0, 12, entryNotice(uint16(selected.ID), e)) != nil {
							return false
						}
						if tutorialSession.Completed && tutorialSession.Active && (cmd == 72 || selected.Level >= journal567.MaxLevel) {
							return resultReturnToTown("odyssey_end")
						}
						return true
					}
					tutorialSession.Exit()
					tutorialSession = next
					selected.FatigueUsed, selected.Fatigue = next.FatigueUsed, next.FatigueLimit
					townSession.Role.FatigueUsed, questSession.Role.FatigueUsed = next.FatigueUsed, next.FatigueUsed
					normalGate, selectorReturnPending, dungeonWornRefreshPending = false, false, false
					autoCardAt, nextDungeonAt, nextDungeon = time.Time{}, time.Time{}, nil
					if cmd == 2062 && send(1, 2062, []byte{1}) != nil {
						return false
					}
					if send(0, 27, make([]byte, 45)) != nil {
						return false
					}
					for _, p := range append(packets, orderActor(next.Actor, 1)) {
						if send(p.Kind, p.ID, p.Body) != nil {
							return false
						}
					}
					event(map[string]any{"kind": "odyssey_next", "dungeon": id, "role": selected.ID, "command": cmd, "fatigue_used": next.FatigueUsed})
					return true
				}
				returnNormal := func(reason string) bool {
					wasArbitrator := tutorialSession.Arbitrator != nil
					storyScene.leave(questSession, tutorialSession)
					silentScene.leave(questSession, tutorialSession)
					wasOdyssey := login567 && tutorialSession.Odyssey
					wasTraining := tutorialSession.Training
					wasDestiny := destiny.owns(tutorialSession, selected.ID)
					wasTrial := destiny3Config != nil && inDestiny3(tutorialSession, selected.ID)
					wasDead := tutorialSession.PlayerDead()
					returnPackets, returnErr := normalReturnPackets(tutorialSession, townSession)
					if returnErr != nil {
						event(map[string]any{"kind": "dungeon_return_rejected", "role": selected.ID, "error": returnErr.Error()})
						return true
					}
					settledTrialExit := login567 && wasTrial && reason == "destiny3_settled_exit567"
					returnPackets = destiny3ReturnPackets567(returnPackets, settledTrialExit)
					if wasArbitrator {
						_ = store.AbandonArbitrator567(context.Background(), selected.ID, tutorialSession.Run)
						n, err := store.RecoverArbitrator567(context.Background(), selected.ID)
						if err != nil {
							event(map[string]any{"kind": "arbitrator_recovery_error", "error": err.Error()})
						} else if n > 0 {
							items, ie := store.Items(context.Background(), selected.ID)
							gold, ge := store.Gold(context.Background(), selected.ID)
							if ie == nil && ge == nil {
								returnPackets = append(returnPackets, entryPacket(tutorial.Packet{Name: "arbitrator_recovered", Kind: 0, ID: 13, Body: gamewire.MainInventorySnapshot(items, gold)}))
							}
						}
						if questSession != nil {
							questSession.InDungeon = false
						}
					}
					for _, p := range recoverOrderPackets(tutorialSession) {
						returnPackets = append(returnPackets, entryPacket(p))
					}
					selected.FatigueUsed, selected.Fatigue = tutorialSession.FatigueUsed, tutorialSession.FatigueLimit
					normalGate = false
					dungeonWornRefreshPending = false
					autoCardAt = time.Time{}
					nextDungeonAt = time.Time{}
					nextDungeon = nil
					tutorialSession = nil
					destiny = nil
					trial = nil
					corridor = nil
					lastExit.record(time.Now(), townSession)
					// Match self-repair C42: fatigue, ACK, town placement, N3 town
					// state, then restore appearance/stats in the destination scene.
					// Never rebuild a town actor while the client is still in battle.
					for _, p := range returnPackets {
						if send(p.Kind, p.ID, p.Body) != nil {
							return false
						}
						if login567 && p.Kind == 0 && p.ID == 3 {
							items, e := store.Items(context.Background(), selected.ID)
							if e != nil {
								return false
							}
							artifactSession.syncOutfit(pvfEquipment, *selected, items)
							if !primeTransitionAvatar567("after_normal_return_state") {
								return false
							}
							xp, e := store.TotalExperience(context.Background(), selected.ID)
							if e != nil {
								return false
							}
							detail, e := equipmentDetailBody(actorDetailEntryBody, selected.ID, items, currentSkillTrees, xp)
							if e != nil {
								event(map[string]any{"kind": "return_actor_detail_error", "role": selected.ID, "error": e.Error()})
								return false
							}
							if send(0, 2, detail) != nil {
								return false
							}
							actorDetailRefreshed = true
							fame, _ := wornFameForRoleXP567(selected.ID, items, xp)
							selected.Fame, townSession.Role.Fame = fame, fame
							if questSession != nil {
								questSession.Role.Fame = fame
							}
							event(map[string]any{"kind": "dungeon_return_actor_restored", "role": selected.ID, "fame": fame, "worn_rows": detail[gamewire.ActorDetail565EquipmentOffset]})
						}
					}
					if questSession != nil {
						if wasTraining {
							questSession.InDungeon = false
						}
						if wasTrial {
							questSession.InDungeon = false
						}
						total, err := store.TotalExperience(context.Background(), selected.ID)
						if err != nil {
							return false
						}
						previousLevel := selected.Level
						selected.Level = gameplay.Level(total)
						questSession.Role.Level = selected.Level
						townSession.Role.Level = selected.Level
						if selected.Awakening != 0 && previousLevel != selected.Level || login567 && catalog.CrossedDecemberGrant567(selected.Profession, selected.Growth, previousLevel, selected.Level) {
							var info []byte
							currentSkillTrees, info, err = loadRoleSkillTrees(store, *selected, starter, gameplay, hotbar)
							if err != nil {
								event(map[string]any{"kind": "skill_refresh_error", "error": err.Error()})
								return false
							}
							if send(0, 19, info) != nil {
								return false
							}
						}
						if wasOdyssey && !syncOdysseyTown() {
							return false
						}
						qp, err := questSession.Refresh()
						if err != nil {
							return false
						}
						for _, p := range qp {
							if send(p.Kind, p.ID, p.Body) != nil {
								return false
							}
						}
					}
					if wasTrial && !settledTrialExit && !refreshDestiny3Actor(store, selected.ID, "destiny3_combat_restored", refreshActorDetail, event) {
						return false
					}
					if wasTrial && !destiny3Config.syncGrowth(store, selected.ID, time.Now(), send, event) {
						return false
					}
					if wasDestiny {
						if profile, err := store.DestinyStatus(context.Background(), selected.ID); err != nil {
							event(map[string]any{"kind": "destiny_status_error", "role": selected.ID, "error": err.Error()})
						} else if send(0, 2047, gamewire.DestinyStatus(profile)) != nil {
							return false
						}
					}
					// The C# return batch restores the selected skin only after the
					// entire return finishes, never while its dungeon is active.
					if settledTrialExit {
						// C35/C2423 can still deliver the pending refresh when the native
						// result scene is ready; do not asynchronously rebuild it.
						wornFallbackAt = time.Time{}
						event(map[string]any{"kind": "destiny3_settled_exit567_ready_pending", "role": selected.ID})
					}
					if login567 && !settledTrialExit && !reapplyWeaponSkin567("after_normal_return") {
						return false
					}
					event(map[string]any{"kind": "dungeon_return_to_town", "role": selected.ID, "dead": wasDead, "reason": reason, "position": townSession.Position})
					return sendCNAlarm()
				}
				sendLife := func(packets []tutorial.Packet, trigger string, seq uint16) bool {
					for _, p := range packets {
						if send(p.Kind, p.ID, p.Body) != nil {
							return false
						}
						event(map[string]any{"kind": p.Name, "command": p.ID, "role": selected.ID, "dungeon": tutorialSession.Dungeon.ID, "map": tutorialSession.Room.ID, "sequence": seq, "trigger": trigger})
					}
					if len(packets) > 0 && packets[0].Name == "player_revived" {
						if balance, err := store.StoredCera(context.Background(), selected.ID); err == nil {
							return send(0, 53, gamewire.CeraBalance(balance, wallet.Token, wallet.HappyToken)) == nil
						} else {
							event(map[string]any{"kind": "revive_balance_error", "role": selected.ID, "error": err.Error()})
						}
					}
					return true
				}
				startSilentTruth := func() bool {
					if silentTruthScene == nil || c.Type != 22 || selected == nil || questSession == nil || townSession == nil || normalGate || selectorReturnPending || landingPending || nextDungeon != nil || raid.roster.Key != 0 || len(deferredBirth) != 0 || tutorialSession != nil && tutorialSession.Active {
						return true
					}
					questSession.InDungeon = false
					scene, pk, err := silentScene.tryStart(silentTruthScene, questSession)
					if err != nil {
						event(map[string]any{"kind": "late_story_silent_truth_error", "error": err.Error()})
						return true
					}
					if scene == nil {
						return true
					}
					tutorialSession = scene
					lastExit = recentDungeonExit{}
					for _, p := range pk {
						if send(p.Kind, p.ID, p.Body) != nil {
							return false
						}
					}
					event(map[string]any{"kind": "late_story_silent_truth_started", "role": selected.ID})
					return true
				}
				startStory21029 := func() bool {
					if story21029Scene == nil || c.Type != 22 || selected == nil || questSession == nil || townSession == nil || normalGate || selectorReturnPending || landingPending || nextDungeon != nil || raid.roster.Key != 0 || len(deferredBirth) != 0 || tutorialSession != nil && tutorialSession.Active {
						return true
					}
					questSession.InDungeon = false
					scene, packets, err := storyScene.tryStart(story21029Scene, questSession)
					if err != nil {
						event(map[string]any{"kind": "early_story_scene_entry_error", "error": err.Error()})
						return true
					}
					if scene == nil {
						return true
					}
					tutorialSession = scene
					lastExit = recentDungeonExit{}
					for _, p := range packets {
						if send(p.Kind, p.ID, p.Body) != nil {
							return false
						}
					}
					event(map[string]any{"kind": "early_story_scene_started", "role": selected.ID, "quest": catalog.Story21029Quest, "dungeon": scene.Dungeon.ID})
					return true
				}
				startPrelude := func() bool {
					if !cn567 || selected == nil || questSession == nil || townSession == nil || c.Type != 22 ||
						normalGate || selectorReturnPending || landingPending || nextDungeon != nil ||
						raid.roster.Key != 0 || len(deferredBirth) != 0 || tutorialSession != nil && tutorialSession.Active {
						return true
					}
					questSession.InDungeon = false
					scene, packets, err := enterAscension567(ascensionScene, questSession)
					if err != nil {
						event(map[string]any{"kind": "ascension_entry_rejected", "role": selected.ID, "error": err.Error()})
						return send(0, 12, entryNotice(uint16(selected.ID), entryDenied("请在赛丽亚房间接取登仙录前置任务后再进入。"))) == nil
					}
					tutorialSession = scene
					lastExit = recentDungeonExit{}
					for _, p := range packets {
						if send(p.Kind, p.ID, p.Body) != nil {
							return false
						}
					}
					event(map[string]any{"kind": "ascension_scene_started", "role": selected.ID, "dungeon": scene.Dungeon.ID, "map": scene.Room.ID})
					return true
				}
				for i := 0; ; i++ {
					activity.tick(time.Now(), false)
					if oathClearRefreshRole != 0 {
						if selected != nil && selected.ID == oathClearRefreshRole {
							packets, err := storedOathEntry567(store, oathSeason, selected.Level)
							if err != nil {
								event(map[string]any{"kind": "oath_clear_refresh_error", "error": err.Error()})
							} else if !sendRaid(packets) {
								return
							}
						}
						oathClearRefreshRole = 0
					}
					if *nativePet567 == "true" && selected != nil && townSession != nil && len(deferredBirth) == 0 {
						now := time.Now()
						if petClockRole != selected.ID {
							petClockSession = fmt.Sprintf("%s-pet-%d-%d", base, selected.ID, now.UnixNano())
							if err := store.BeginPetClock567(context.Background(), selected.ID, petClockSession, now); err != nil {
								event(map[string]any{"kind": "pet_clock_error", "error": err.Error()})
								return
							}
							petClockRole = selected.ID
							petTickAt = now.Add(10 * time.Second)
						} else if !now.Before(petTickAt) {
							changed, err := store.AdvancePetClock567(context.Background(), selected.ID, petClockSession, now, tutorialSession != nil && tutorialSession.Active && tutorialSession.Loaded && !tutorialSession.Completed)
							if err != nil {
								event(map[string]any{"kind": "pet_clock_error", "error": err.Error()})
								return
							}
							petTickAt = now.Add(10 * time.Second)
							if changed {
								items, err := store.Items(context.Background(), selected.ID)
								if err != nil {
									return
								}
								packets, err := creatureSnapshot(items)
								if err != nil || !sendRaid(packets) {
									return
								}
							}
						}
					} else {
						petClockRole = 0
						petTickAt = time.Time{}
					}

					if selected != nil && megaphone.flush(uint16(selected.ID), send) != nil {
						return
					}
					if selected != nil && medicineState.speedRole != 0 && !medicineState.reconcile(selected.ID, medicineTown(), time.Now(), func() bool {
						items, err := store.Items(context.Background(), selected.ID)
						return err == nil && refreshActorDetail("town_medicine_speed", items, selected.ID, true)
					}) {
						return
					}
					if corridor != nil {
						if selected == nil || tutorialSession != corridor.scene || !tutorialSession.Active || tutorialSession.Role != selected.ID {
							corridor = nil
						} else if !time.Now().Before(corridor.deadline()) {
							pp, leave, err := corridor.tick(time.Now())
							if err != nil {
								event(map[string]any{"kind": "cloister_timer_error", "error": err.Error(), "role": selected.ID})
								leave = true
							}
							event(map[string]any{"kind": "cloister_timer", "floor": tutorialSession.Room.Y, "cleared": corridor.floors, "finished": corridor.finished, "leave": leave})
							if !sendRaid(pp) || leave && !returnNormal("cloister_exit") {
								return
							}
							continue
						}
					}
					if e := recovery.heartbeat(time.Now()); e != nil {
						event(map[string]any{"kind": "legion_resume_error", "error": e.Error()})
						return
					}
					// Reconcile after any accepted movement or teleport, before
					// reading the next frame. Rejected moves never change Position.
					if selected != nil && raid.roster.Key != 0 && raid.roster.State == 0 && (tutorialSession == nil || !tutorialSession.Active) {
						previous := raid.roster.Area
						packets, err := raid.syncLobby(c, selected.ID, townSession)
						if err != nil {
							event(map[string]any{"kind": "raid_roster_error", "channel_type": c.Type, "raid": raid.rule.Raid, "role": selected.ID, "error": err.Error()})
						} else if len(packets) > 0 {
							if !sendRaid(packets) {
								return
							}
							event(map[string]any{"kind": "raid_roster_moved", "channel_type": c.Type, "raid": raid.rule.Raid, "role": selected.ID, "group": raid.roster.Key, "from": previous, "area": raid.roster.Area, "party": raid.roster.Party})
						}
					}
					if selected != nil && canSyncConquests(*selected) && (weekly.owner != selected.ID || !time.Now().Before(weekly.until)) {
						loadConquestPanel(*selected, time.Now())
						if !sendConquestPanel("refresh") {
							return
						}
					}
					if at := conquest.timer(); !at.IsZero() && !time.Now().Before(at) {
						if !conquestRequest(0, nil) {
							return
						}
						continue
					}
					if !legion.readyAt.IsZero() && !time.Now().Before(legion.readyAt) {
						if !legionRequest(0, nil) {
							return
						}
						continue
					}
					if !run.nextAt.IsZero() && !time.Now().Before(run.nextAt) {
						run.nextAt = time.Time{}
						if raid.battle != nil && raid.roster.State == 2 {
							if selected == nil || townSession == nil {
								return
							}
							before, node, count := raid.battle.board.Phase, raid.location, raid.battle.board.Clears
							judgmentKey := run.key
							next, packets, err := raid.tickJudgment(time.Now(), &run, townSession, tutorialSession)
							if err != nil {
								event(map[string]any{"kind": "judgment_advance_error", "role": selected.ID, "phase": before, "location": node, "error": err.Error()})
								run.nextAt = time.Now().Add(5 * time.Second)
								if !sendRaid([]gamewire.RaidPacket{soloNotice(uint16(selected.ID), "审判进度更新失败，已保留进度，5 秒后自动重试。")}) {
									return
								}
								continue
							}
							ended := raid.battle == nil
							if ended || raid.atCamp {
								clearSoloScene()
							} else if next != nil {
								installRaidScene(next)
							}
							ev := map[string]any{"kind": "judgment_advanced", "role": selected.ID, "from_phase": before, "from_location": node, "location": raid.location, "at_camp": raid.atCamp, "clears": count}
							if ended {
								ev["kind"] = "judgment_ended"
								ev["victory"] = before == 3
								if before == 3 {
									activity.groupClear(judgmentKey, false, false, selected.Fame, 15)
									if guildProgressRules != nil {
										_, e := store.RecordGuildClear(context.Background(), "local-stage1", selected.ID, guildProgressRules, "raid", judgmentKey, time.Now())
										if e != nil {
											event(map[string]any{"kind": "guild_clear_error", "error": e.Error()})
										}
									}
								}
							} else {
								ev["phase"] = raid.battle.board.Phase
								ev["clears"] = raid.battle.board.Clears
							}
							if next != nil {
								ev["dungeon"] = next.Dungeon.ID
								ev["map"] = next.Room.ID
							}
							event(ev)
							if !sendRaid(packets) || ended && !sendCNAlarm() {
								return
							}
							continue
						}
						if run.content >= 101 {
							if !legionRequest(39, nil) {
								return
							}
							continue
						}
						if selected != nil && townSession != nil && raid.soloDefeated(tutorialSession, &run) {
							packets, err := raid.retreatSolo(tutorialSession, townSession, &run, 0, nil)
							if err != nil {
								event(map[string]any{"kind": "raid_retreat_error", "role": selected.ID, "error": err.Error()})
							} else {
								clearSoloScene()
								if !sendRaid(packets) {
									return
								}
							}
							continue
						}
						if selected == nil || townSession == nil || !run.cleared(tutorialSession) {
							continue
						}
						id := raid.rule.Raid
						difficulty := raid.roster.Request.Difficulty()
						raidKey := run.key
						next, packets, err := run.advance(time.Now(), &raid, townSession, tutorialSession, solo.raidPool(raid.roster), login567)
						if err != nil {
							event(map[string]any{"kind": "raid_advance_error", "difficulty": difficulty, "role": selected.ID, "raid": id, "error": err.Error()})
							run.nextAt = time.Now().Add(5 * time.Second)
							if !sendRaid([]gamewire.RaidPacket{soloNotice(uint16(selected.ID), "本关结算暂时失败，5 秒后自动重试。")}) {
								return
							}
							continue
						}
						if next == nil && id == 14 && raid.atCamp {
							clearSoloScene()
							event(map[string]any{"kind": "diregie_board_ready", "role": selected.ID, "difficulty": difficulty, "stage": run.stage, "stages": len(run.stages)})
						} else if next == nil {
							activity.groupClear(raidKey, false, false, selected.Fame, uint32(id))
							if mode, ok := oathRaidDifficulty567(difficulty); ok {
								recordOathClear(*selected, 4, uint32(id), mode, raidKey)
							}
							if guildProgressRules != nil {
								_, e := store.RecordGuildClear(context.Background(), "local-stage1", selected.ID, guildProgressRules, "raid", raidKey, time.Now())
								if e != nil {
									event(map[string]any{"kind": "guild_clear_error", "error": e.Error()})
								}
							}
							clearSoloScene()
							event(map[string]any{"kind": "raid_settled", "difficulty": difficulty, "role": selected.ID, "raid": id})
						} else {
							installRaidScene(next)
							event(map[string]any{"kind": "raid_advanced", "difficulty": difficulty, "role": selected.ID, "raid": id, "stage": run.stage, "dungeon": next.Dungeon.ID, "map": next.Room.ID})
						}
						if !sendRaid(packets) || next == nil && !raid.atCamp && ((refreshDirectSoloRewards != nil && !refreshDirectSoloRewards("raid_settlement")) || !sendCNAlarm()) {
							return
						}
						continue
					}
					deathAt := soloDeathDeadline(tutorialSession, townSession, selected)
					if !deathAt.IsZero() && !time.Now().Before(deathAt) {
						packets, leave, err := tutorialSession.RecoverDeath(time.Now())
						if err != nil {
							event(map[string]any{"kind": "death_recovery_error", "role": selected.ID, "error": err.Error()})
						} else if leave {
							if !returnNormal("death_timeout") {
								return
							}
						} else if !sendLife(packets, "death_purchase", 0) {
							return
						}
						continue
					}
					if !raid.readyAt.IsZero() && !time.Now().Before(raid.readyAt) {
						if selected == nil || townSession == nil || !townSession.Transient || !raids.allowTown(c.Type, townSession.Position.Town) || normalGate || (tutorialSession != nil && tutorialSession.Active) {
							if !sendRaid(raid.leave()) {
								return
							}
							continue
						}
						items, err := store.Items(context.Background(), selected.ID)
						if err != nil {
							if !sendRaid(raid.leave()) || send(0, 12, entryNotice(uint16(selected.ID), err)) != nil {
								return
							}
							continue
						}
						selected.Fame, _ = wornFameForRole567(selected.ID, items, selected.Level)
						townSession.Role.Fame = selected.Fame
						scene, packets, err := raid.enterSolo(time.Now(), michaelaHome, townSession, selected, &run)
						if err != nil {
							event(map[string]any{"kind": "raid_entry_error", "raid": raid.rule.Raid, "role": selected.ID, "error": err.Error()})
							if !sendRaid(raid.leave()) || send(0, 12, entryNotice(uint16(selected.ID), err)) != nil {
								return
							}
							continue
						}
						if scene == nil && raid.rule.Raid == 14 && raid.atCamp {
							clearSoloScene()
							if !sendRaid(packets) {
								return
							}
							event(map[string]any{"kind": "diregie_board_ready", "role": selected.ID, "difficulty": raid.roster.Request.Difficulty(), "stage": run.stage, "stages": len(run.stages)})
							continue
						}
						installRaidScene(scene)
						if !sendRaid(packets) {
							return
						}
						event(map[string]any{"kind": "raid_started", "difficulty": raid.roster.Request.Difficulty(), "options": raid.roster.Request.Options, "hp_scale_percent": raid.roster.Request.HPScalePercent(), "raid": raid.rule.Raid, "stages": len(raid.course), "role": selected.ID, "map": scene.Room.ID, "dungeon": scene.Dungeon.ID})
					}
					// The probe lifetime bounds the session; character UI input may
					// legitimately remain idle longer than the old capture timeout.
					// Current card flow auto-selects the free row after four seconds;
					// use the socket deadline as this session's single-threaded timer.
					if disguiseState.Role != 0 && !disguiseState.Active(disguiseState.Role, time.Now()) {
						disguiseState = activeDisguise567{}
						if !refreshDisguiseAppearance("disguise_expired") {
							return
						}
					}
					deadline := autoCardAt
					var panelAt time.Time
					if selected != nil && canSyncConquests(*selected) && weekly.owner == selected.ID {
						panelAt = weekly.until
					}
					if !village.deadline().IsZero() && !time.Now().Before(village.deadline()) {
						if townSession == nil || selected == nil || selected.ID != village.role || townSession.Transient || townSession.Position.Town != village.town || normalGate || nextDungeon != nil || tutorialSession != nil && tutorialSession.Active {
							village = dnlVisit{}
						} else if err := village.refresh(dnlEntryEnv(store, selected, send, event), time.Now()); err != nil {
							event(map[string]any{"kind": "dnl_deferred_error", "role": selected.ID, "error": err.Error()})
						}
					}
					for _, at := range []time.Time{village.deadline(), nextDungeonAt, wornFallbackAt, avatarRowsAt, raid.readyAt, deathAt, run.nextAt, legion.readyAt, conquest.timer(), medicineState.until, petTickAt, panelAt, corridor.deadline(), disguiseState.Until} {
						if !at.IsZero() && (deadline.IsZero() || at.Before(deadline)) {
							deadline = at
						}
					}
					// Reconcile stable instance bindings after a completed game request.
					if buffCatalog != nil && selected != nil && townSession != nil && len(deferredBirth) == 0 && len(currentSkillTrees[0]) > 0 && (buffDirty || buffRole != selected.ID) {
						buffDirty = false
						prof, e := starter.Profession(selected.Profession)
						if e == nil {
							policy := makeBuffPolicy(*selected, prof, currentSkillTrees[0], buffCatalog, buffLookup)
							state, e := store.BuffSwap(context.Background(), selected.ID, policy)
							if e == nil {
								body, e := gamewire.BuffSwapSnapshot(state)
								if e == nil && (buffRole != selected.ID || !bytes.Equal(body, buffLast)) {
									if send(0, gamewire.BuffSwapNotification, body) != nil {
										return
									}
									buffRole, buffLast = selected.ID, body
								}
							} else {
								event(map[string]any{"kind": "buff_swap_snapshot_error", "role": selected.ID, "error": e.Error()})
							}
						}
					}
					if assaultPlan567 != nil && selected != nil && medicineTown() && c.Type == 22 {
						day, _ := catalog.AssaultDayKey567(time.Now())
						if townSession.Position.Town != assaultPlan567.Town || townSession.Position.Area != assaultPlan567.Area {
							assaultSentRole = 0
						} else if assaultSentRole != selected.ID || assaultSentDay != day {
							st, e := store.AssaultStatus567(context.Background(), selected.ID, assaultPlan567, qc.Source.Checksum, townSession.Position, time.Now())
							if e == nil {
								if send(0, 1524, gamewire.AssaultStatusBody567(st)) != nil {
									return
								}
								assaultSentRole, assaultSentDay = selected.ID, day
							}
						}
					}
					if knightShieldRules567 != nil && selected != nil && selected.Profession == 12 && medicineTown() && knightShieldSentRole != selected.ID {
						v, e := store.KnightShieldState567(context.Background(), selected.ID, knightShieldRules567)
						if e == nil {
							if send(0, 567, gamewire.KnightShieldBody567(v, false)) != nil {
								return
							}
							knightShieldSentRole = selected.ID
						}
					}
					if skyRules567 != nil && selected != nil && medicineTown() && (skySentRole != selected.ID || time.Since(skyPoll) >= time.Second) {
						skyPoll = time.Now()
						v, e := store.SkyState567(context.Background(), selected.ID, skyRules567, skyPoll)
						if e == nil {
							body := gamewire.SkyInfo567(v)
							if skySentRole != selected.ID || !bytes.Equal(skyLast, body) {
								if send(0, 2870, body) != nil {
									return
								}
								skySentRole, skyLast = selected.ID, body
							}
						}
					}
					if accountVaultRules != nil && selected != nil && medicineTown() && accountVaultSentRole != selected.ID {
						state, err := store.AccountVault(context.Background(), selected.ID, accountVaultRules, catalogItem)
						if err == nil {
							if state.Capacity > 0 {
								body, e := gamewire.AccountVaultBody(state)
								if e != nil || send(0, 13, body) != nil {
									return
								}
							}
							accountVaultSentRole = selected.ID
						} else {
							event(map[string]any{"kind": "account_vault_init_error", "role": selected.ID, "error": err.Error()})
							accountVaultSentRole = selected.ID
						}
					}
					if marriageRules != nil && selected != nil && medicineTown() && (marriageSentRole != selected.ID || marriageTown != townSession.Position.Town || marriageArea != townSession.Position.Area) {
						now := time.Now()
						if err := store.MarriageDaily(context.Background(), selected.ID, marriageRules, marriageDay(now)); err != nil {
							event(map[string]any{"kind": "marriage_daily_error", "role": selected.ID, "error": err.Error()})
						}
						if err := store.MarriageDailyTickets(context.Background(), selected.ID, marriageDay(now.Add(-6*time.Hour)), catalogItem); err != nil {
							event(map[string]any{"kind": "marriage_ticket_error", "role": selected.ID, "error": err.Error()})
						}
						if err := marriagePublish(context.Background(), store, selected.ID, townSession.Position.Town == 101 && townSession.Position.Area == 0, now, catalogItem, send); err != nil {
							return
						}
						relation, e := store.Marriage(context.Background(), selected.ID)
						if e == nil && relation.State == 4 {
							items, e := store.Items(context.Background(), selected.ID)
							if e != nil {
								return
							}
							gold, e := store.Gold(context.Background(), selected.ID)
							if e != nil {
								return
							}
							if send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
								return
							}
						}
						marriageSentRole, marriageTown, marriageArea = selected.ID, townSession.Position.Town, townSession.Position.Area
					}
					if weiyangRules567 != nil && selected != nil {
						ready := c.Type == 69 && townSession != nil && townSession.Role.ID == selected.ID && townSession.Position.Town == 126 && len(deferredBirth) == 0 && !normalGate && !selectorReturnPending && !landingPending && nextDungeon == nil && (tutorialSession == nil || !tutorialSession.Active)
						if e := weiyangSelector567.seed(store, selected.ID, ready, weiyangRules567, send); e != nil {
							event(map[string]any{"kind": "weiyang567_inventory_error", "error": e.Error()})
							return
						}
					}
					if (workshopOpts.emblemDisjoint || workshopOpts.emblemUpgrade) && selected != nil && medicineTown() {
						if e := workshopSession.seedCommon(store, selected.ID, catalogItem, workshopOpts.emblemUpgrade, send); e != nil {
							event(map[string]any{"kind": "workshop567_common_error", "error": e.Error()})
						}
					}
					if login567 && selected != nil && townSession != nil && len(deferredBirth) == 0 {
						if !syncStarShards567("town_poll") {
							return
						}
					}
					if sharedMaterialActive && selected != nil && townSession != nil && len(deferredBirth) == 0 && (materialRole != selected.ID || time.Since(materialPoll) >= time.Second) {
						materialPoll = time.Now()
						rows, revision, e := store.SharedMaterialRows(context.Background(), selected.ID)
						if e != nil {
							event(map[string]any{"kind": "shared_material_snapshot_error", "role": selected.ID, "error": e.Error()})
							return
						}
						if len(rows) > 0 && (materialRole != selected.ID || materialRevision != revision) {
							body, e := gamewire.SharedMaterialSnapshot(rows)
							if e != nil || send(0, 13, body) != nil {
								return
							}
							materialRole, materialRevision = selected.ID, revision
						}
					}
					if login567 && eventInventoryActive && selected != nil && townSession != nil && len(deferredBirth) == 0 && (eventInvRole != selected.ID || time.Since(eventInvPoll) >= time.Second) {
						eventInvPoll = time.Now()
						rows, rev, e := store.EventAccountInventory567(context.Background(), selected.ID)
						if e != nil {
							event(map[string]any{"kind": "event_inventory_snapshot_error", "error": e.Error()})
							return
						}
						if eventInvRole != selected.ID || eventInvRevision != rev {
							body, e := eventInventorySnapshot567(rows)
							if e != nil || send(0, 13, body) != nil {
								return
							}
							eventInvRole, eventInvRevision = selected.ID, rev
						}
					}
					if cubeRules != nil && selected != nil && townSession != nil && len(deferredBirth) == 0 && (cubeRole != selected.ID || time.Since(cubePoll) >= time.Second) {
						cubePoll = time.Now()
						selection, e := store.CubeContractCurrent(context.Background(), selected.ID, cubeRules, cubePoll)
						if e != nil {
							event(map[string]any{"kind": "cube_contract_state_error", "role": selected.ID, "error": e.Error()})
							return
						}
						if cubeRole != selected.ID || cubeLast != selection {
							if send(0, 889, gamewire.CubeContractSnapshot(selection)) != nil {
								return
							}
							cubeRole, cubeLast = selected.ID, selection
						}
					}
					// All remote social output is drained by this connection's own
					// writer. No parallel goroutine writes to an authenticated socket.
					if humanSocial != nil {
						if humanClient != nil && (selected == nil || humanClient.role != selected.ID) {
							humanSocial.detach(humanClient)
							humanClient = nil
						}
						if selected != nil && medicineTown() && humanClient == nil {
							if ident, e := store.SocialIdentity(context.Background(), selected.ID); e == nil {
								humanClient = humanSocial.attach(ident, byte(c.ServerID), socialChannelNo)
							}
						}
						if humanClient != nil {
							var t, a uint32
							if townSession != nil {
								t, a = townSession.Position.Town, townSession.Position.Area
							}
							humanSocial.update(humanClient, *selected, t, a, medicineTown())
							if townSession != nil && (weddingFeatures.ceremony || weddingFeatures.visit) {
								humanSocial.updateWeddingPosition567(humanClient, townSession.Position)
							}

							q, dirty := humanSocial.drain(humanClient)
							if dirty {
								if v, e := socialFriendsSnapshot(context.Background(), store, humanSocial, humanClient); e == nil {
									q = append(q, v...)
								}
							}
							for _, p := range q {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
							}
						}
					}
					if selected != nil && (weddingFeatures.ceremony || weddingFeatures.capsule || weddingFeatures.visit) {
						if e := weddingFeatureSession.tick(weddingFeatures, store, *selected, townSession, medicineTown(), humanSocial, humanClient, send); e != nil {
							event(map[string]any{"kind": "wedding_feature_tick_error", "role": selected.ID, "error": e.Error()})
						}
					}
					conn.SetReadDeadline(deadline)
					frame, e := frames.Read(conn)
					if e != nil {
						if ne, ok := e.(net.Error); ok && ne.Timeout() {
							if at := village.deadline(); !at.IsZero() && !time.Now().Before(at) {
								continue
							}
							if at := corridor.deadline(); !at.IsZero() && !time.Now().Before(at) {
								continue
							}
							if (!petTickAt.IsZero() && !time.Now().Before(petTickAt)) || (!panelAt.IsZero() && !time.Now().Before(panelAt)) {
								continue
							}
							if !medicineState.until.IsZero() && !time.Now().Before(medicineState.until) {
								continue
							}
							if !disguiseState.Until.IsZero() && !time.Now().Before(disguiseState.Until) {
								continue
							}
							if at := conquest.timer(); !at.IsZero() && !time.Now().Before(at) {
								continue
							}
						}
						if ne, ok := e.(net.Error); ok && ne.Timeout() && (!run.nextAt.IsZero() && !time.Now().Before(run.nextAt) || !legion.readyAt.IsZero() && !time.Now().Before(legion.readyAt)) {
							continue
						}
						if ne, ok := e.(net.Error); ok && ne.Timeout() && !deathAt.IsZero() && !time.Now().Before(deathAt) {
							continue
						}
						if ne, ok := e.(net.Error); ok && ne.Timeout() && !raid.readyAt.IsZero() && !time.Now().Before(raid.readyAt) {
							continue
						}
						if ne, ok := e.(net.Error); ok && ne.Timeout() && !avatarRowsAt.IsZero() && !time.Now().Before(avatarRowsAt) {
							avatarRowsAt = time.Time{}
							if selected != nil {
								if err := deliverAvatarInventory(store, selected.ID, send); err != nil {
									event(map[string]any{"kind": "avatar_delivery_error", "error": err.Error()})
								} else {
									event(map[string]any{"kind": "avatar_delivery_sent", "role": selected.ID})
								}
							}
							continue
						}
						if ne, ok := e.(net.Error); ok && ne.Timeout() && !wornFallbackAt.IsZero() && !time.Now().Before(wornFallbackAt) {
							wornFallbackAt = time.Time{}
							if wornRefreshPending && len(deferredBirth) == 0 && selected != nil && townSession != nil && (!login567 || (!normalGate && !selectorReturnPending && nextDungeon == nil && (tutorialSession == nil || !tutorialSession.Active))) {
								if !refreshWorn("worn_refreshed_after_entry_timer", map[string]any{"position": townSession.Position, "delay_ms": 2500}) {
									return
								}
							}
							continue
						}
						if ne, ok := e.(net.Error); ok && ne.Timeout() && !nextDungeonAt.IsZero() && !time.Now().Before(nextDungeonAt) {
							nextDungeonAt = time.Time{}
							session := nextDungeon
							nextDungeon = nil
							if session == nil || selected == nil {
								continue
							}
							packets, startErr := session.StartAfterResult()
							if startErr != nil {
								event(map[string]any{"kind": "result_next_dungeon_start_error", "error": startErr.Error(), "dungeon": session.Dungeon.ID})
								continue
							}
							tutorialSession = session
							normalGate = true
							for _, p := range packets {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
								os.WriteFile(filepath.Join(*out, fmt.Sprintf("%s-%s.bin", base, p.Name)), p.Body, 0600)
								event(map[string]any{"kind": "next_" + p.Name, "command": p.ID, "plain_bytes": len(p.Body), "dungeon": session.Dungeon.ID, "map": session.Room.ID})
							}
							event(map[string]any{"kind": "result_next_dungeon_started", "role": selected.ID, "dungeon": session.Dungeon.ID, "quest": session.Dungeon.QuestID, "map": session.Room.ID})
							continue
						}
						if ne, ok := e.(net.Error); ok && ne.Timeout() && !autoCardAt.IsZero() && !time.Now().Before(autoCardAt) {
							autoCardAt = time.Time{}
							if tutorialSession == nil {
								continue
							}
							packets, cardErr := tutorialSession.Settlement(71, []byte{0})
							if cardErr != nil {
								event(map[string]any{"kind": "card_auto_select_rejected", "error": cardErr.Error()})
								continue
							}
							for _, p := range packets {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
								event(map[string]any{"kind": "card_auto_" + p.Name, "command": p.ID, "plain_bytes": len(p.Body)})
							}
							continue
						}
						if diag != nil {
							diag.end("read", e, time.Now())
						}
						event(map[string]any{"kind": "game_read_end", "error": e.Error()})
						return
					}
					if diag != nil {
						diag.received(frame.Kind, frame.ID, time.Now())
					}
					if officialActive {
						reply, summary, pe := officialSession.Process(frame.Raw)
						if pe != nil {
							event(map[string]any{"kind": "official_login_error", "command": frame.ID, "error": pe.Error()})
							return
						}
						if len(reply) > 0 {
							if _, we := conn.Write(reply); we != nil {
								return
							}
						}
						event(map[string]any{"kind": "official_login_step", "command": frame.ID, "plain_bytes": summary.PlainBytes, "reply_bytes": len(reply), "state": officialSession.State(),
							"provider": summary.Provider, "login_flag": summary.LoginFlag, "context": summary.ContextCode, "final_flag": summary.FinalFlag, "version": summary.VersionWords})
						if officialSession.State() == "login-reply-sent" {
							// A CN hello already contains the full N1. Repeating it here
							// would trigger another login while the roster is loading.
							delivery, alreadySent, sendErr := channelInfo565.SendOnce(send)
							if sendErr != nil {
								event(map[string]any{"kind": "channel_info_error", "error": sendErr.Error()})
								return
							}
							if !alreadySent {
								event(map[string]any{
									"kind": "channel_info_sent", "command": 1, "type": 0,
									"server_id": c.ServerID, "channel_id": c.ChannelID,
									"source_type": c.SourceType, "keys_bytes": len(keys),
									"plain_bytes": len(delivery.Body), "seed": delivery.Seed,
									"server_time": delivery.ServerTime,
								})
							}
							officialActive = false
							logged, prechecked, prelogged = true, true, true
						}
						continue
					}
					name := fmt.Sprintf("%s-request-%d-id-%d.bin", base, i, frame.ID)
					os.WriteFile(filepath.Join(*out, name), frame.Raw, 0600)
					requestEvent := map[string]any{"kind": "game_request", "command": frame.ID, "type": frame.Kind, "bytes": len(frame.Raw), "fixture": name}
					if road != nil && townSession != nil && townSession.Position.Town == catalog.PrimevalRoadTown {
						requestEvent["road_area"] = townSession.Position.Area
						if tutorialSession != nil && tutorialSession.PrimevalRoad != nil && tutorialSession.Active {
							requestEvent["road_map"] = tutorialSession.Room.ID
							requestEvent["road_maze"] = tutorialSession.Dungeon.MazeIndex
							requestEvent["road_dead"] = len(tutorialSession.Dead)
							requestEvent["road_cleared"] = tutorialSession.Completed
						}
					}
					event(requestEvent)
					plain, e := cryptoref.DecryptPayload(keys[:334], frame.ID, frame.Raw[13:])
					if e != nil {
						event(map[string]any{"kind": "decrypt_failed", "command": frame.ID, "error": e.Error()})
						return
					}
					os.WriteFile(filepath.Join(*out, name+".decrypted"), plain, 0600)
					if *legacy83_95Observe567 && (c.Type == 83 || c.Type == 95) && selected != nil && frame.Kind == 1 {
						switch frame.ID {
						case 12, 15, 16, 2065, 2164, 2165, 2166, 2285:
							ev := map[string]any{"kind": "legacy83_95_observed", "channel": c.Type, "command": frame.ID, "length": len(plain)}
							if frame.ID == 12 {
								if mode, err := gamewire.Legacy83_95PartyModeCandidate567(c.Type, plain); err == nil {
									ev["party_mode"] = mode
								}
							} else {
								if parsed, err := gamewire.DecodeLegacy83_95Candidate567(c.Type, frame.ID, plain); err == nil {
									ev["shape_valid"] = true
									ev["decoded_command"] = parsed.ID
								}
							}
							event(ev)
							// No successful battle/entry response is inferred from a candidate request.
							continue
						}
					}
					if *auctionRoomSource567 != "" && c.Type == world.AuctionRoomChannel567 && selected != nil && frame.Kind == 1 && (auctionRoomBlocks567(frame.ID) || legion.handles(frame.ID)) {
						event(map[string]any{"kind": "auction_room_observation_blocked", "command": frame.ID, "plain_bytes": len(plain)})
						if send(0, 12, entryNotice(uint16(selected.ID), fmt.Errorf("Independent auction business is unavailable; room observation only"))) != nil {
							return
						}
						continue
					}
					if *asrahanPreObserve567 && c.Type == world.AsrahanPreChannel567 && selected != nil && frame.Kind == 1 && asrahanPreObservationBlocks567(frame.ID) {
						event(map[string]any{"kind": "asrahan_pre_observation_entry_blocked", "role": selected.ID, "command": frame.ID, "plain_bytes": len(plain)})
						if send(0, 12, entryNotice(uint16(selected.ID), fmt.Errorf("Asrahan pre battle is not implemented; recruitment lobby observation only"))) != nil {
							return
						}
						continue
					}

					if *paradoxPreview567 && c.Type == world.ParadoxChannel567 && selected != nil && frame.Kind == 1 && frame.ID >= 2393 && frame.ID <= 2399 {
						if townSession == nil || !townSession.Transient || townSession.Position.Town != 238 || townSession.Position.Area > 1 || normalGate || selectorReturnPending || landingPending || nextDungeon != nil || (tutorialSession != nil && tutorialSession.Active) || selected.Level < 115 {
							if send(1, frame.ID, []byte{0, 22, 0}) != nil {
								return
							}
							continue
						}
						if frame.ID == 2399 {
							env := compatOpEnv{store: store, role: selected, send: send, event: event, plain: plain, raw: frame.Raw, op: frame.ID, session: base, seq: cn115Sequence(frame.Raw)}
							if err := paradoxHunt(env); err != nil {
								event(map[string]any{"kind": "paradox_hunt_error", "error": err.Error()})
								return
							}
							continue
						}
						var disc *characters.ParadoxDiscover567
						valid := len(plain) == 8 || len(plain) == 16
						var response []byte
						switch frame.ID {
						case 2393:
							if valid {
								selector := plain[0]
								if len(plain) == 8 {
									selector = plain[1]
								}
								if selector > 1 {
									valid = false
								}
								response = []byte{1, selector, 0, 0, 0, 0}
							}
						case 2395:
							if valid {
								r, e := gamewire.ParseParadoxDiscovery567(plain, 0)
								if e != nil {
									valid = false
								} else {
									disc = &r
									response = []byte{1, 0, 0, 0, 0, r.Area, r.Cell}
								}
							}
						case 2397:
							if valid {
								if plain[0] == 0 && plain[1] != 0 {
									valid = false
								}
								response = []byte{1}
							}
						default:
							valid = false
						}
						if !valid {
							if send(1, frame.ID, []byte{0, 22, 0}) != nil {
								return
							}
							continue
						}
						_, packed, e := paradoxBoardView567(context.Background(), store, *selected, paradoxCatalog567, byte(c.ServerID), disc)
						if e != nil {
							event(map[string]any{"kind": "paradox_preview_refused", "error": e.Error()})
							if send(1, frame.ID, []byte{0, 22, 0}) != nil {
								return
							}
							continue
						}
						if send(1, frame.ID, response) != nil {
							return
						}
						for _, p := range packed {
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
						}
						continue
					}
					if engravedObservationActive567 && c.Type == world.EngravedChannel567 && selected != nil && frame.Kind == 1 && (frame.ID == 12 || frame.ID == 2285) {
						if ev := observeEngravedEntry567(c.Type, frame.ID, plain); ev != nil {
							event(ev)
						}
						// Observations are never interpreted as a successful raid request.
						continue
					}
					if frame.ID != 1270 && frame.ID != 1716 {
						buffDirty = true
					}
					if buffCatalog != nil && selected != nil && frame.Kind == 1 && frame.ID == gamewire.BuffSwapEdit {
						var editErr error
						if townSession == nil || len(deferredBirth) != 0 || (tutorialSession != nil && tutorialSession.Active) || (questSession != nil && questSession.InDungeon) {
							editErr = fmt.Errorf("buff editing requires a ready town actor")
						} else {
							prof, err := starter.Profession(selected.Profession)
							if err != nil {
								editErr = err
							} else {
								policy := makeBuffPolicy(*selected, prof, currentSkillTrees[0], buffCatalog, buffLookup)
								key := fmt.Sprintf("buff:%s:%d", base, binary.LittleEndian.Uint16(frame.Raw[11:13]))
								editErr = store.EditBuffSwap(context.Background(), selected.ID, key, plain, policy)
							}
						}
						if send(1, frame.ID, gamewire.BuffSwapResult(editErr == nil)) != nil {
							return
						}
						if editErr != nil {
							event(map[string]any{"kind": "buff_swap_rejected", "role": selected.ID, "error": editErr.Error()})
						}
						buffRole = 0
						buffDirty = true
						continue
					}
					if *guildMembershipPreviewFlag && guildPreviewRules != nil && login567 && selected != nil && frame.Kind == 1 && townSession != nil && !townSession.Transient && !normalGate && (tutorialSession == nil || !tutorialSession.Active) {
						if frame.ID == 67 && len(plain) == 0 {
							if guildProgressRules != nil {
								g, e := store.RecordGuildAttendance(context.Background(), "local-stage1", selected.ID, guildProgressRules, time.Now())
								if e != nil {
									event(map[string]any{"kind": "guild_attendance_error", "error": e.Error()})
								} else if g.Applied {
									event(map[string]any{"kind": "guild_attendance", "coins": g.Coins, "pending": g.Pending})
									if g.BagChanged {
										if bag, e := mailInventory(context.Background(), store, selected.ID); e == nil {
											if send(bag.Kind, bag.ID, bag.Body) != nil {
												return
											}
										}
									}
								}
							}

							if e := guildMembership.sync(context.Background(), store, *selected, byte(c.ServerID), *guildPreviewRules, time.Now(), send); e != nil {
								event(map[string]any{"kind": "guild_membership_preview_sync_error", "error": e.Error()})
							}
						}
						key := fmt.Sprintf("%s-guild-%d-%d-%d", base, frame.ID, binary.LittleEndian.Uint16(frame.Raw[11:13]), i/65536)
						if guildProgressRules != nil {
							cargoHandled, cargoErr := handleGuildCargo(context.Background(), store, *selected, guildProgressRules, catalogItem, frame.ID, plain, key, time.Now(), send)
							if cargoErr != nil {
								event(map[string]any{"kind": "guild_cargo_error", "error": cargoErr.Error()})
								continue
							}
							if cargoHandled {
								continue
							}
							var refreshGuildStats func() error
							if *guildStatsPreviewFlag && gamewire.IsEntry565ActorDetail(actorDetailEntryBody) {
								refreshGuildStats = func() error {
									items, err := store.Items(context.Background(), selected.ID)
									if err != nil {
										return err
									}
									if !refreshActorDetail("guild_stat_contract", items, selected.ID, true) {
										return fmt.Errorf("send guild stat refresh")
									}
									return nil
								}
							}
							handled, e := handleGuildProgress(context.Background(), store, *selected, guildProgressRules, frame.ID, plain, key, byte(c.ServerID), time.Now(), send, refreshGuildStats)
							if e != nil {
								event(map[string]any{"kind": "guild_progress_error", "error": e.Error()})
								continue
							}
							if handled {
								continue
							}
						}
						handled, guildErr := guildMembership.handle(context.Background(), store, *selected, frame.ID, plain, key, byte(c.ServerID), *guildPreviewRules, time.Now(), send)
						if guildErr != nil {
							event(map[string]any{"kind": "guild_membership_preview_error", "command": frame.ID, "error": guildErr.Error()})
							continue
						}
						if handled {
							event(map[string]any{"kind": "guild_membership_preview", "command": frame.ID})
							continue
						}
					}
					if guildPreviewRules != nil && login567 && selected != nil && frame.Kind == 1 {
						handled, guildErr := handleGuildQuery567(context.Background(), store, *selected, frame.ID, plain, byte(c.ServerID), byte(c.ChannelID), *guildPreviewRules, time.Now(), send, event)
						if guildErr != nil {
							event(map[string]any{"kind": "guild_readonly_preview_error", "command": frame.ID, "error": guildErr.Error()})
							continue
						}
						if handled {
							continue
						}
					}
					if accountVaultRules != nil && selected != nil && frame.Kind == 1 {
						sharedMove := frame.ID == 19 && len(plain) == 32 && (plain[0] == 12 || plain[11] == 12)
						sharedSort := frame.ID == 20 && len(plain) >= 8 && plain[0] == 12
						if sharedMove || sharedSort || frame.ID >= 305 && frame.ID <= 308 {
							var err error
							var ack []byte
							key := fmt.Sprintf("account-vault:%s:%d:%d", base, frame.ID, binary.LittleEndian.Uint16(frame.Raw[11:13]))
							if !medicineTown() {
								err = fmt.Errorf("account storage requires town")
							} else {
								switch {
								case sharedMove:
									var move characters.BagMove
									move, err = characters.DecodeBagMove(plain)
									if err == nil {
										var amount uint32
										amount, err = store.MoveAccountVault(context.Background(), selected.ID, accountVaultRules, catalogItem, key, plain, move)
										ack = gamewire.ItemMoveAck(move.FromSpace, move.FromSlot, move.ToSpace, move.ToSlot)
										binary.LittleEndian.PutUint32(ack[4:], amount)
									}
								case sharedSort:
									count := int(binary.LittleEndian.Uint16(plain[2:]))
									if 4+count*2 > len(plain) || len(plain)-(4+count*2) > 11 || len(plain)%8 != 0 {
										err = fmt.Errorf("invalid shared sort envelope")
									} else {
										slots := make([]uint16, count)
										for i := range slots {
											slots[i] = binary.LittleEndian.Uint16(plain[4+2*i:])
										}
										err = store.SortAccountVault(context.Background(), selected.ID, accountVaultRules, catalogItem, key, plain, slots)
									}
									ack = make([]byte, 16)
									ack[0] = 1
									binary.LittleEndian.PutUint32(ack[1:], 4)
									ack[5], ack[6], ack[7] = 8, 12, 16
								case frame.ID == 305 || frame.ID == 306:
									if len(plain) != 0 {
										err = fmt.Errorf("invalid account storage upgrade request")
									} else {
										err = store.UpgradeAccountVault(context.Background(), selected.ID, accountVaultRules, catalogItem, key, []byte{byte(frame.ID)}, frame.ID == 305)
									}
									ack = gamewire.AccountVaultUpgradeAck(frame.ID)
								default:
									if len(plain) != 8 && len(plain) != 16 {
										err = fmt.Errorf("invalid gold transfer length")
									} else {
										amount := binary.LittleEndian.Uint32(plain)
										err = store.AccountVaultGold(context.Background(), selected.ID, accountVaultRules, catalogItem, key, plain, amount, frame.ID == 307)
										ack = gamewire.AccountVaultGoldAck(amount)
									}
								}
							}
							if err != nil {
								event(map[string]any{"kind": "account_vault_rejected", "role": selected.ID, "command": frame.ID, "error": err.Error()})
								if sharedSort {
									ack = make([]byte, 16)
									ack[1] = 19
									binary.LittleEndian.PutUint32(ack[3:], 4)
									ack[7], ack[8], ack[9], ack[10] = 8, 12, 16, 19
								} else {
									ack = []byte{0, 19, 0}
								}
							}
							if send(1, frame.ID, ack) != nil {
								return
							}
							if err == nil {
								items, e := store.Items(context.Background(), selected.ID)
								if e != nil {
									return
								}
								gold, e := store.Gold(context.Background(), selected.ID)
								if e != nil {
									return
								}
								if send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
									return
								}
								if sharedMove && (plain[0] == 2 || plain[11] == 2) {
									cap, rows, e := store.Vault(context.Background(), selected.ID)
									if e != nil {
										return
									}
									list := make([]gamewire.ItemRecord, 0, len(rows))
									for _, i := range rows {
										list = append(list, gamewire.StoredItemRecord(i))
									}
									if send(0, 13, gamewire.PersonalVault(cap, list)) != nil {
										return
									}
								}
							}
							accountVaultSentRole = 0
							continue
						}
					}
					if weiyangRules567 != nil && selected != nil && c.Type == 69 && frame.Kind == 1 && (frame.ID == 15 || frame.ID == 16) {
						event(map[string]any{"kind": "weiyang567_unverified_dungeon_request", "role": selected.ID, "command": frame.ID})
						continue
					}
					if marriageRules != nil && selected != nil && frame.Kind == 1 && weddingFeatures.enabled(frame.ID, plain) {
						key := fmt.Sprintf("wedding-extra:%s:%d:%d", base, frame.ID, binary.LittleEndian.Uint16(frame.Raw[11:13]))
						if handled, e := weddingFeatureSession.handle(weddingFeatures, store, *selected, frame.ID, plain, key, medicineTown(), townSession, humanSocial, humanClient, weddingCeremonyRules, catalogItem, send, event); handled {
							if e != nil {
								event(map[string]any{"kind": "wedding_feature_delivery_error", "error": e.Error()})
								return
							}
							continue
						}
					}
					if marriageRules != nil && selected != nil && frame.Kind == 1 && marriageCommand(frame.ID) {
						isTown := medicineTown()
						home := isTown && townSession.Position.Town == 101 && townSession.Position.Area == 0
						key := fmt.Sprintf("marriage:%s:%d:%d", base, frame.ID, binary.LittleEndian.Uint16(frame.Raw[11:13]))
						bags, err := handleMarriage(context.Background(), store, marriageRules, selected.ID, frame.ID, plain, key, isTown, home, catalogItem, send)
						if err != nil {
							event(map[string]any{"kind": "marriage_command_error", "role": selected.ID, "command": frame.ID, "error": err.Error()})
							return
						}
						if bags {
							items, e := store.Items(context.Background(), selected.ID)
							if e != nil {
								return
							}
							gold, e := store.Gold(context.Background(), selected.ID)
							if e != nil {
								return
							}
							if send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
								return
							}
						}
						continue
					}
					if humanSocial != nil && humanClient != nil && selected != nil && humanClient.role == selected.ID && frame.Kind == 1 {
						// Real multi-player battle still requires the native group
						// dungeon synchronization path. Never pretend an AI is a spouse
						// or run separate singleton battles under a shared roster.
						ids, leader := humanSocial.members(humanClient)
						if len(ids) > 1 && frame.ID == 16 {
							if send(1, 16, []byte{0, 4, 0}) != nil {
								return
							}
							if msg, e := gamewire.SystemNotice(uint16(selected.ID), "真人队伍战斗尚未接入当前版本，请先离队后单人进入。"); e == nil && send(0, 12, msg) != nil {
								return
							}
							continue
						}
						if len(ids) > 1 && frame.ID == 2062 {
							if leader {
								if send(1, 2062, []byte{0, 4, 0}) != nil {
									return
								}
							}
							continue
						}
						if medicineTown() || frame.ID == 17 || frame.ID == 1677 {
							key := fmt.Sprintf("social:%s:%d:%d", base, frame.ID, binary.LittleEndian.Uint16(frame.Raw[11:13]))
							if handled, ack := socialCommand(context.Background(), store, humanSocial, humanClient, frame.ID, plain, key); handled {
								if len(ack) > 0 && send(1, frame.ID, ack) != nil {
									return
								}
								continue
							}
						}
					}
					latePrelude := cn567 && frame.Kind == 1 && preludeExit.observe(questSession, frame.ID, plain, time.Now())
					if preludeGate != nil && frame.ID != 16 && frame.ID != 1270 && frame.ID != 1716 {
						preludeGate = nil
					}
					if frame.Kind == 1 && frame.ID == firstGate {
						// After CHANNELINFO activation the client sends another
						// initial gate on the already-authenticated game
						// socket. It is a valid Gate2496Request, not an ordinary
						// gameplay command; acknowledge it with the canonical
						// accepted gate reply while keeping the current role
						// login state untouched.
						if _, gateErr := cnlogin56515.DecodeFirstGate(firstGate, plain); gateErr != nil {
							event(map[string]any{"kind": fmt.Sprintf("gate%d_invalid", firstGate), "error": gateErr.Error()})
						} else {
							reply, replyErr := cnlogin56515.EncodeGateReply(keys[:334], firstGate, true, 0)
							if replyErr != nil {
								event(map[string]any{"kind": fmt.Sprintf("gate%d_reply_error", firstGate), "error": replyErr.Error()})
								return
							}
							if writeErr := writeGame(1, frame.ID, nil, reply); writeErr != nil {
								return
							}
							event(map[string]any{"kind": fmt.Sprintf("gate%d_reply_sent", firstGate), "command": firstGate, "accepted": true, "plain_bytes": len(plain), "reply_bytes": len(reply)})
							continue
						}
					}
					if frame.Kind == 1 && frame.ID == cnlogin56515.CommandGate1554 && !officialActive {
						// After CHANNELINFO and the character-list exchange the
						// client sends a second Gate1554 (empty account, capacity
						// 64, env 9) on the already-authenticated game socket.
						// Validate it with the structured decoder and answer the
						// canonical accepted gate reply; do not route it to the
						// legacy local-stage1 prelogin shape check below.
						if _, gateErr := cnlogin56515.DecodeGate1554(plain); gateErr != nil {
							event(map[string]any{"kind": "gate1554_invalid", "error": gateErr.Error()})
						} else {
							reply, replyErr := cnlogin56515.EncodeGateReply(keys[:334], cnlogin56515.CommandGate1554, true, 0)
							if replyErr != nil {
								event(map[string]any{"kind": "gate1554_reply_error", "error": replyErr.Error()})
								return
							}
							if writeErr := writeGame(1, frame.ID, nil, reply); writeErr != nil {
								return
							}
							event(map[string]any{"kind": "gate1554_reply_sent", "command": 1554, "accepted": true, "plain_bytes": len(plain), "reply_bytes": len(reply)})
							continue
						}
					}
					// C1716 starts on the character list, before C4. The adjacent
					// empty C1270 has separate mailbox polling semantics.
					if cn56 && logged && frame.Kind == 1 && frame.ID == 1716 {
						reply, valid := gamewire.LatencyEchoCN56(plain)
						if !valid {
							event(map[string]any{"kind": "latency_cn56_invalid", "bytes": len(plain), "build": *clientBuild})
							continue
						}
						if err := send(1, 1716, reply); err != nil {
							event(map[string]any{"kind": "latency_cn56_write_failed", "error": err.Error(), "build": *clientBuild})
							return
						}
						continue
					}
					if login567 && selected != nil && frame.Kind == 1 && frame.ID == 27 && upgradeTickets != nil {
						handled, ok := handleEpicPrimerJar567(store, *selected, plain, fmt.Sprintf("%s:%d", base, binary.LittleEndian.Uint16(frame.Raw[11:])), medicineTown(), upgradeTickets, send, event)
						if !ok {
							return
						}
						if handled {
							continue
						}
					}
					if season567 != nil && season567.devil != nil && selected != nil && frame.Kind == 1 {
						switch {
						case frame.ID == 64 && len(plain) >= 11 && store.DevilProduct(binary.LittleEndian.Uint32(plain[7:])):
							key := fmt.Sprintf("%s:%d", base, binary.LittleEndian.Uint16(frame.Raw[11:]))
							if !devil.buy(selected.ID, key, plain, wallet, medicineTown()) {
								return
							}
							continue
						case frame.ID == 897 && len(plain) == 80 && binary.LittleEndian.Uint16(plain) == 1,
							frame.ID == 23 && devilAutoRepair(plain),
							frame.ID == 9 && len(plain) == 16 && binary.LittleEndian.Uint16(plain) <= 1:
							if !devil.service(selected.ID, frame.ID, binary.LittleEndian.Uint16(frame.Raw[11:]), plain, medicineTown(), tutorialSession) {
								return
							}
							continue
						case frame.ID == 27 && len(plain) == 8 && upgradeTickets != nil:
							handled, ok := devil.jar(*selected, plain, binary.LittleEndian.Uint16(frame.Raw[11:]), medicineTown(), upgradeTickets, season567.devil)
							if !ok {
								return
							}
							if handled {
								continue
							}
						case frame.ID == 1270 && !devil.refresh(selected.ID, false):
							return
						}
					}
					if cloister != nil && c.Type == 22 && selected != nil && townSession != nil && frame.Kind == 1 {
						if frame.ID == gamewire.CloisterAllocate {
							set, err := gamewire.CloisterAllocation(plain)
							if err == nil && (townSession.Transient || selected.Level < 110 || selected.Mode == characters.CharacterModeOdyssey || tutorialSession != nil && tutorialSession.Active) {
								err = fmt.Errorf("请返回城镇后调整回廊成长点。")
							}
							var p gamewire.RaidPacket
							if err == nil {
								p, err = cloisterProfilePacket(cloister, store, selected.ID, time.Now(), &set)
							}
							if err != nil {
								event(map[string]any{"kind": "cloister_allocate_rejected", "error": err.Error()})
								if send(0, 12, entryNotice(uint16(selected.ID), err)) != nil {
									return
								}
							} else if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
							continue
						}
						if corridor != nil && corridor.scene == tutorialSession && corridor.handles(frame.ID) {
							pp, err := corridor.handle(frame.ID, plain, time.Now())
							rec := map[string]any{"kind": "cloister_step", "role": selected.ID, "command": frame.ID, "len": len(plain), "floor": tutorialSession.Room.Y, "map": tutorialSession.Room.ID, "cleared": corridor.floors, "select": corridor.waiting, "finished": corridor.finished}
							if err != nil {
								rec["error"] = err.Error()
								if send(1, frame.ID, []byte{0, 4, 0}) != nil {
									return
								}
							}
							event(rec)
							if !sendRaid(pp) {
								return
							}
							continue
						}
						if frame.ID >= gamewire.CloisterSelect && frame.ID <= gamewire.CloisterReport {
							event(map[string]any{"kind": "cloister_outside_run", "command": frame.ID, "town": townSession.Position.Town, "len": len(plain)})
							if send(1, frame.ID, []byte{0, 4, 0}) != nil {
								return
							}
							continue
						}
						if (frame.ID == 15 || frame.ID == 16) && len(plain) >= 4 {
							id := binary.LittleEndian.Uint32(plain)
							if cloisterEntryRequest(cloister, townSession.Position, frame.ID, plain) &&
								(id != 0 || selected.Level >= 110 && selected.Mode != characters.CharacterModeOdyssey && !townSession.Transient) {
								var next *cloisterRun
								var pp []gamewire.RaidPacket
								var err error
								if len(deferredBirth) != 0 || nextDungeon != nil || raid.roster.Key != 0 || tutorialSession != nil && tutorialSession.Active {
									err = fmt.Errorf("请先退出当前副本或攻坚队。")
								} else {
									next, pp, err = beginCloister(cloister, townSession, frame.ID, plain, time.Now())
								}
								if err != nil {
									event(map[string]any{"kind": "cloister_entry_rejected", "command": frame.ID, "dungeon": id, "error": err.Error()})
									if send(1, frame.ID, []byte{0, 4, 0}) != nil || send(0, 12, entryNotice(uint16(selected.ID), err)) != nil {
										return
									}
									continue
								}
								normalGate, selectorReturnPending = true, false
								lastExit = recentDungeonExit{}
								if next != nil {
									corridor, tutorialSession = next, next.scene
									if questSession != nil {
										questSession.InDungeon = true
									}
								}
								gateEvent := map[string]any{"kind": "cloister_gate", "command": frame.ID, "role": selected.ID, "requested": id, "dungeon": id}
								if next != nil {
									gateEvent["dungeon"], gateEvent["map"], gateEvent["week"] = next.week.Dungeon.ID, next.scene.Room.ID, next.week.Index
								}
								event(gateEvent)
								if !sendRaid(pp) {
									return
								}
								continue
							}
						}
					}
					if destiny3Config != nil && c.Type == 22 && selected != nil && frame.Kind == 1 && gamewire.IsDestiny3Change(frame.ID, plain) {
						ready := townSession != nil && !townSession.Transient && len(deferredBirth) == 0 && !normalGate &&
							nextDungeon == nil && (tutorialSession == nil || !tutorialSession.Active)
						if !destiny3Config.changeGrowth(store, selected.ID, time.Now(), frame.ID, plain, ready, send, event) {
							return
						}
						continue
					}
					if login567 && logged && activities != nil && frame.Kind == 1 && frame.ID == 681 {
						if handled, e := handleNativePassBind567(store, activities.passes567, plain, selected == nil, send, event); handled {
							if e != nil {
								return
							}
							continue
						}
					}
					if activities != nil && frame.Kind == 1 && (frame.ID == 680 || frame.ID == 681) && len(plain) >= 4 {
						id := binary.LittleEndian.Uint32(plain)
						if activities.retired567[id] {
							// A queued panel click can arrive during return to selection.
							// Never send role-specific data after that session ended.
							event(map[string]any{"kind": "retired_activity_request", "activity": id, "command": frame.ID})
							if selected != nil && activity.role == selected.ID && activity.role != 0 {
								if err := send(1, frame.ID, attendanceReply(frame.ID, characters.LocalAttendanceAction{Event: id}, 8)); err != nil {
									return
								}
							}
							continue
						}
					}
					if login567 && selected != nil && frame.Kind == 1 && frame.ID == 17 && summonerPresetChat(plain, uint16(selected.ID)) {
						if send(1, 17, []byte{1}) != nil {
							return
						}
						msg := "请在普通城镇使用115级三觉召唤师。"
						if medicineTown() && selected.Profession == 3 && selected.Growth == 2 && selected.Awakening == 3 && selected.Level == 115 {
							req := store.SummonerPreset567(context.Background(), selected.ID)
							next, packets, err := applySkillRequest(29, 0, req, store, *selected, starter, gameplay, hotbar, currentSkillTrees, actorDetailEntryBody)
							if err != nil {
								event(map[string]any{"kind": "summoner_preset_rejected", "role": selected.ID, "error": err.Error()})
								msg = "召唤师加点未保存，请检查技能页和契约状态。"
								if err == characters.ErrPresetInUse {
									msg = "两页共用技能点，已有加点或第一页定制，已保留原方案。"
								}
							} else {
								currentSkillTrees = next
								// No client purchase is waiting for a C29 acknowledgement.
								for _, packet := range packets {
									if packet.Kind == 0 && send(packet.Kind, packet.ID, packet.Body) != nil {
										return
									}
								}
								if !sendCombos(*selected, currentSkillTrees) {
									return
								}
								event(map[string]any{"kind": "summoner_preset_saved", "role": selected.ID})
								msg = "已按新版召唤师方案分配第一页技能、进化和突破。"
							}
						}
						if notice, e := gamewire.SystemNotice(uint16(selected.ID), msg); e == nil && send(0, 12, notice) != nil {
							return
						}
						continue
					}
					if activities != nil && selected != nil && frame.Kind == 1 && (frame.ID == 17 || frame.ID == 680 || frame.ID == 681 || login567 && frame.ID == 2486) {
						if frame.ID == 17 && historyChoices != nil {
							if handled, err := activity.history567(activityChat(plain, uint16(selected.ID)), historyProducts, historyChoices, historyBoosters, *selected, medicineTown()); handled {
								if err != nil {
									activity.report("history", err)
								}
								continue
							}
						}
						handled, err := activity.handle(frame.ID, plain, binary.LittleEndian.Uint16(frame.Raw[11:13]), time.Now())
						if err != nil {
							activity.report("request", err)
						}
						if handled {
							event(map[string]any{"kind": "local_activity_request", "role": selected.ID, "command": frame.ID, "ok": err == nil})
							if !sendCNAlarm() {
								return
							}
							continue
						}
					}
					if cn56 && selected != nil && frame.Kind == 1 && (frame.ID == 120 || frame.ID == 1270) {
						if frame.ID == 120 {
							cnMailReady = true
						}
						if !sendCNAlarm() {
							return
						}
					}
					// Poll durable unread state in the existing connection loop. No
					// concurrent socket writer; offline recipients get it after login.
					if selected != nil && frame.ID == 1270 && *clientBuild == "55.9.19.0" {
						oldUsed, _, fatigueErr := store.FatigueState(context.Background(), selected.ID)
						if fatigueErr == nil {
							fatigueErr = store.RefreshDailyFatigue(context.Background(), time.Now())
						}
						if fatigueErr != nil {
							event(map[string]any{"kind": "fatigue_refresh_error", "error": fatigueErr.Error()})
							return
						}
						used, limit, fatigueErr := store.FatigueState(context.Background(), selected.ID)
						if fatigueErr != nil {
							return
						}
						selected.FatigueUsed = used
						selected.Fatigue = limit
						if tutorialSession != nil {
							tutorialSession.FatigueUsed = used
							tutorialSession.FatigueLimit = limit
						}
						if oldUsed != used {
							if send(0, 36, gamewire.FatigueState(used, limit)) != nil {
								return
							}
							event(map[string]any{"kind": "daily_fatigue_reset", "role": selected.ID, "used": used, "limit": limit})
						}
						mails, mailErr := store.Mails(context.Background(), selected.ID)
						if mailErr != nil {
							event(map[string]any{"kind": "mail_alarm_error", "error": mailErr.Error()})
						} else {
							unread := 0
							for _, m := range mails {
								if m.State == 1 {
									unread++
								}
							}
							if mailAlarmRole != selected.ID || mailAlarmCount != unread {
								if send(0, 99, binary.LittleEndian.AppendUint16(nil, uint16(unread))) != nil {
									return
								}
								mailAlarmRole, mailAlarmCount = selected.ID, unread
							}
						}
					}
					if logged && frame.ID == 2285 && len(plain) == 0 {
						//145a27200 EXIT_GAME requests the optional end-session
						//briefing before the actual CMD3 exit confirmation. The
						//current handler14569ae90 requires128 bytes and opens
						//the exit window even with no populated briefing rows.
						//No gameplay reward or progression is granted here.
						body := make([]byte, 129)
						body[0] = 1
						if send(1, 2285, body) != nil {
							return
						}
						event(map[string]any{"kind": "exit_briefing_empty", "scope": "no supported optional content summary; exit confirmation unlocked"})
						continue
					}
					if login567 && selected != nil && logged && frame.Kind == 1 && frame.ID == 2377 && len(plain) >= 3 && gamewire.IsQuickAutoOptions567(plain[1], plain[2]) {
						if err := saveQuickAuto567(context.Background(), store, selected.ID, plain, send); err != nil {
							event(map[string]any{"kind": "quick_auto_save_error", "role": selected.ID, "scope": plain[1], "group": plain[2], "error": err.Error()})
						} else {
							event(map[string]any{"kind": "quick_auto_saved", "role": selected.ID, "scope": plain[1], "group": plain[2]})
						}
						continue
					}
					if login567 && selected != nil && logged && frame.Kind == 1 && frame.ID == 2377 && len(plain) >= 3 && plain[1] == 0 && gamewire.CharacterSettingCapacityCN(plain[2]) != 0 {
						group, values, saveErr := gamewire.ParseCharacterSettingsCN(plain)
						if saveErr == nil {
							saveErr = store.SaveCharacterSettingsCN(context.Background(), selected.ID, group, values)
						}
						if saveErr != nil {
							event(map[string]any{"kind": "character_settings_save_error", "role": selected.ID, "error": saveErr.Error()})
							continue
						}
						reply, saveErr := gamewire.CharacterSettingsAckCN(plain)
						if saveErr != nil {
							event(map[string]any{"kind": "character_settings_ack_error", "role": selected.ID, "error": saveErr.Error()})
							continue
						}
						if len(reply) > 0 && send(1, 2377, reply) != nil {
							return
						}
						event(map[string]any{"kind": "character_settings_saved", "role": selected.ID, "group": group, "count": len(values)})
						continue
					}
					if cn56 && logged && frame.Kind == 1 && frame.ID == 2377 && len(plain) >= 3 && gamewire.IsHotkeyGroupCN(plain[2]) {
						seq := binary.LittleEndian.Uint16(frame.Raw[11:])
						if selected == nil || seq == lastHotkeySeq || seq-lastHotkeySeq >= 0x8000 {
							continue
						}
						if err := saveHotkeysCN(context.Background(), store, selected.ID, plain, send); err != nil {
							event(map[string]any{"kind": "hotkeys_save_error", "role": selected.ID, "group": plain[2], "error": err.Error()})
							continue
						}
						lastHotkeySeq = seq
						event(map[string]any{"kind": "hotkeys_saved", "role": selected.ID, "scope": plain[1], "group": plain[2], "count": binary.LittleEndian.Uint32(plain[4:])})
						continue
					}
					if cn56 && logged && frame.Kind == 1 && frame.ID == 2377 && len(plain) >= 3 && plain[1] == 1 && plain[2] == 1 {
						if login567 && selected != nil {
							result, e := saveRoleDisplayCN(context.Background(), store, selected.ID, plain, lastAppearanceGearChange, time.Now())
							if e != nil {
								event(map[string]any{"kind": "character_display_save_error", "error": e.Error()})
								continue
							}
							if len(result.reply) > 0 && send(1, 2377, result.reply) != nil {
								return
							}
							if result.effect && *legacyAppearanceWire567 {
								if result.previous == 1 && (result.next == 2 || result.next == 3) {
									off, _ := gamewire.DisplayEffectNotice567(uint16(selected.ID), 0)
									if send(0, 343, off) != nil {
										return
									}
									time.Sleep(300 * time.Millisecond)
								}
								body, _ := gamewire.DisplayEffectNotice567(uint16(selected.ID), result.next)
								if send(0, 343, body) != nil {
									return
								}
							}
							event(map[string]any{"kind": "character_display_options_saved", "role": selected.ID, "effect": result.effect, "suppressed_gear_reset": result.suppressed})
							continue
						}
						reply, saveErr := saveDisplayCN(context.Background(), store, plain)
						if saveErr != nil {
							event(map[string]any{"kind": "display_save_error", "error": saveErr.Error()})
							continue
						}
						if send(1, 2377, reply) != nil {
							return
						}
						event(map[string]any{"kind": "display_options_saved", "count": binary.LittleEndian.Uint32(plain[4:])})
						continue
					}
					if login567 && selected != nil && frame.Kind == 1 && frame.ID == 560 && *legacyAppearanceWire567 {
						id, e := gamewire.ParseTitleAnimation567(plain)
						if e == nil {
							e = store.SetTitleAnimation567(context.Background(), selected.ID, id, func(id uint32) bool { def, ok := catalogItem(id); return ok && def.Kind == "[title name]" })
						}
						if e != nil {
							event(map[string]any{"kind": "title_animation_rejected", "role": selected.ID, "error": e.Error()})
							continue
						}
						if send(1, 560, gamewire.TitleAnimationReply567(id)) != nil {
							return
						}
						continue
					}
					if logged && frame.ID == 2286 {
						if err := gamewire.ValidateExitSummaryRequest(plain); err != nil {
							event(map[string]any{"kind": "exit_summary_rejected", "command": 2286, "error": err.Error()})
							continue
						}
						stats := gamewire.DefaultExitSummaryStatistics()
						body, err := gamewire.ExitSummaryReply(stats)
						if err != nil {
							event(map[string]any{"kind": "exit_summary_encode_error", "command": 2286, "error": err.Error()})
							continue
						}
						if send(1, 2286, body) != nil {
							return
						}
						event(map[string]any{"kind": "exit_summary_sent", "command": 2286, "plain_bytes": len(body), "statistics_bytes": len(stats)})
						continue
					}
					if logged && frame.ID == 7 {
						if err := gamewire.ValidateMenu(7, plain); err != nil {
							event(map[string]any{"kind": "menu_request_rejected", "command": 7, "error": err.Error()})
							continue
						}
						if diag != nil {
							diag.exitCommand = 7
						}
						if send(1, 7, gamewire.MenuAck()) != nil {
							return
						}
						clearSelectionState()
						ack := map[string]any{"kind": "menu_acknowledged", "command": 7}
						if diag != nil && !diag.placement.IsZero() {
							if login567 {
								ack["town_567"] = diag.summary(time.Now())
							} else {
								ack["town_565"] = diag.summary(time.Now())
							}
						}
						event(ack)
						continue
					}
					if logged && frame.ID == 3 {
						if err := gamewire.ValidateMenu(3, plain); err != nil {
							event(map[string]any{"kind": "menu_request_rejected", "command": 3, "error": err.Error()})
							continue
						}
						destination := plain[0]
						if diag != nil {
							diag.exitCommand, diag.channelChange = 3, destination == 1
						}
						if send(1, 3, gamewire.ExitGameReply(gamewire.ExitGameReplyValueDefault)) != nil {
							return
						}
						clearSelectionState()
						event(map[string]any{"kind": "menu_acknowledged", "command": 3, "destination": destination, "plain_bytes": 16})
						event(map[string]any{"kind": "exit_game_reply_sent", "command": 3, "destination": destination, "reply_value": gamewire.ExitGameReplyValueDefault, "plain_bytes": 16, "close": "await_client"})
						// ExitGameCn115.Success is a 16-byte body. The client owns
						// closing the socket (and, for destination==1, channel
						// handoff); wait for EOF/timeout instead of closing first.
						conn.SetReadDeadline(time.Now().Add(5 * time.Second))
						for {
							nextFrame, waitErr := frames.Read(conn)
							if waitErr != nil {
								if diag != nil {
									diag.end("read", waitErr, time.Now())
								}
								if ne, ok := waitErr.(net.Error); ok && ne.Timeout() {
									event(map[string]any{"kind": "exit_game_wait_timeout", "command": 3, "timeout_ms": 5000})
								} else {
									event(map[string]any{"kind": "exit_game_client_closed", "command": 3, "error": waitErr.Error()})
								}
								return
							}
							if diag != nil {
								diag.received(nextFrame.Kind, nextFrame.ID, time.Now())
							}
							event(map[string]any{"kind": "exit_game_unexpected_after_reply", "command": 3, "next_command": nextFrame.ID, "bytes": len(nextFrame.Raw)})
						}
					}
					if login567 && *rosterBackgroundWire567 && logged && selected == nil && rosterBackgroundReady && frame.Kind == 1 && frame.ID == 1725 {
						req, e := gamewire.ParseRosterBackground567(plain)
						seq := binary.LittleEndian.Uint16(frame.Raw[11:13])
						if e == nil && (!rosterBackgroundSeen || int16(seq-rosterBackgroundSeq) > 0) {
							_, e = store.RosterBackground567(context.Background(), "local-stage1", rosterBackgroundRules, &req, time.Now())
							if e == nil {
								rosterBackgroundSeen = true
								rosterBackgroundSeq = seq
							}
						}
						if e != nil {
							event(map[string]any{"kind": "roster_background_select_refused", "error": e.Error()})
						}
						state, e := store.RosterBackground567(context.Background(), "local-stage1", rosterBackgroundRules, nil, time.Now())
						if e == nil {
							body, e := gamewire.RosterBackgroundSnapshot567(state)
							if e == nil && send(0, 1759, body) != nil {
								return
							}
						}
						continue
					}
					if frame.ID == 4 && logged {
						r, err := store.Select(context.Background(), plain)
						if err != nil {
							event(map[string]any{"kind": "select_rejected", "error": err.Error()})
							if send(1, 4, characters.Refusal()) != nil {
								return
							}
							continue
						}
						if selected != nil && selected.ID == r.ID {
							event(map[string]any{"kind": "duplicate_selection_ignored", "id": r.ID})
							continue
						}
						if !enterRole(r) {
							return
						}
						lastHotkeySeq = binary.LittleEndian.Uint16(frame.Raw[11:])
					}
					if login567 && frame.Kind == 1 && selected != nil && gamewire.CollectBoxCommand567(frame.ID) {
						// Capture only bounded gameplay body for validating the 567 variants.
						// No mutation or old-candidate reply unless explicitly enabled.
						evidence := map[string]any{"kind": "collectbox_request567", "role": selected.ID, "command": frame.ID, "bytes": len(plain), "compat": collectBoxes567 != nil}
						if len(plain) <= 32 {
							evidence["body_hex"] = fmt.Sprintf("%x", plain)
						}
						event(evidence)
						if collectBoxes567 != nil {
							if townSession == nil || normalGate || nextDungeon != nil || landingPending || selectorReturnPending || len(deferredBirth) != 0 || (tutorialSession != nil && tutorialSession.Active) {
								event(map[string]any{"kind": "collectbox_busy", "role": selected.ID, "command": frame.ID})
								continue
							}
							items, boxErr := store.Items(context.Background(), selected.ID)
							if boxErr != nil {
								event(map[string]any{"kind": "collectbox_error", "error": boxErr.Error()})
								continue
							}
							xp, boxErr := store.TotalExperience(context.Background(), selected.ID)
							if boxErr != nil {
								event(map[string]any{"kind": "collectbox_error", "error": boxErr.Error()})
								continue
							}
							if len(frame.Raw) < 13 {
								continue
							}
							packets, changed, boxErr := collectBoxSession.handle(collectBoxes567, selected.ID, binary.LittleEndian.Uint16(frame.Raw[11:]), frame.ID, plain, time.Now(), actorDetailEntryBody, items, currentSkillTrees, xp, catalogItem)
							if boxErr != nil {
								event(map[string]any{"kind": "collectbox_rejected", "role": selected.ID, "command": frame.ID, "error": boxErr.Error()})
							}
							if changed {
								selected.Fame, _ = wornFameForRole567(selected.ID, items, selected.Level)
								townSession.Role.Fame = selected.Fame
								if questSession != nil && questSession.Role.ID == selected.ID {
									questSession.Role.Fame = selected.Fame
								}
								actorDetailRefreshed = true
							}
							if !sendRaid(packets) {
								return
							}
							continue
						}
					}
					if destiny3Enabled && (!cn567 || c.Type == 22) && selected != nil && frame.Kind == 1 {
						if frame.ID == 1944 {
							if inDestiny3(tutorialSession, selected.ID) {
								continue
							}
							if len(deferredBirth) != 0 || normalGate || nextDungeon != nil || (tutorialSession != nil && tutorialSession.Active) {
								event(map[string]any{"kind": "destiny3_busy", "role": selected.ID})
								if send(1, 16, []byte{0, 4, 0}) != nil {
									return
								}
								continue
							}
							next, packets, err := enterDestiny3(destiny3Dungeon, *selected, townSession, plain)
							if err != nil {
								event(map[string]any{"kind": "destiny3_entry_rejected", "role": selected.ID, "error": err.Error()})
								if send(1, 16, []byte{0, 4, 0}) != nil || send(0, 12, entryNotice(uint16(selected.ID), err)) != nil {
									return
								}
								continue
							}
							var entryProfile characters.Destiny3Profile
							var effects catalog.Destiny3Effects567
							if destiny3Config != nil && login567 {
								var e error
								entryProfile, e = store.Destiny3Profile(context.Background(), selected.ID, time.Now(), destiny3Config.rewards, destiny3Config.source, nil)
								if e == nil {
									effects, e = destiny3Config.rewards.Effects567(entryProfile.Bless, entryProfile.Equipped)
								}
								if e != nil {
									event(map[string]any{"kind": "destiny3_entry_profile_rejected", "role": selected.ID, "error": e.Error()})
									if send(1, 16, []byte{0, 4, 0}) != nil {
										return
									}
									continue
								}
								if send(0, 2047, gamewire.Destiny3Growth(entryProfile)) != nil {
									return
								}
							}
							tutorialSession = next
							if questSession != nil && questSession.Role.ID == selected.ID {
								questSession.InDungeon = true
							}
							next.Gameplay, next.RandomOptions = &gameplay, &randomOptions
							normalGate, selectorReturnPending, dungeonWornRefreshPending = true, false, false
							lastExit = recentDungeonExit{}
							if destiny3Config != nil {
								trial = destiny3Config.start(next, time.Now())
								if login567 {
									trial.effects = effects
									trial.scalar567 = *destiny3Scalar567 == "true"
									if *destiny3Life567 == "true" {
										if e := next.EnableDestiny3Life567(effects.ExtraLives); e != nil {
											event(map[string]any{"kind": "destiny3_life_config_error", "error": e.Error()})
											return
										}
									}
									event(map[string]any{"kind": "destiny3_effects_bound", "role": selected.ID, "effects": effects, "scalar_opt_in": trial.scalar567, "life_opt_in": *destiny3Life567 == "true"})
								}
								var statErr error
								trial.combat, statErr = destiny3BattleStats(starter, *selected)
								if statErr != nil {
									event(map[string]any{"kind": "destiny3_combat_error", "role": selected.ID, "error": statErr.Error()})
								} else if !refreshDestiny3Actor(store, selected.ID, "destiny3_combat_enter", refreshActorDetail, event) {
									return
								}
								if send(1, 1944, gamewire.Destiny3EntryReply(trial.boards)) != nil {
									return
								}
								event(map[string]any{"kind": "destiny3_boards", "role": selected.ID, "boards": trial.boards, "run": trial.key})
							}
							event(map[string]any{"kind": "destiny3_entered", "role": selected.ID, "dungeon": next.Dungeon.ID, "map": next.Room.ID})
							if !sendRaid(packets) {
								return
							}
							continue
						}
						if inDestiny3(tutorialSession, selected.ID) {
							activeTrial := trial
							if activeTrial != nil && activeTrial.scene != tutorialSession {
								activeTrial = nil
							}
							switch frame.ID {
							case 39:
								if activeTrial == nil {
									continue
								}
								if tutorialSession.Loaded {
									packets, err := activeTrial.retireMonster(plain)
									if err != nil {
										event(map[string]any{"kind": "destiny3_monster_rejected", "error": err.Error()})
									}
									if !sendRaid(packets) {
										return
									}
									if len(packets) == 2 && len(packets[1].Body) > 9 {
										d := activeTrial.relics[activeTrial.completed-1]
										event(map[string]any{"kind": "destiny3_relic_drop", "role": selected.ID, "run": activeTrial.key, "stage": activeTrial.completed,
											"entity": binary.LittleEndian.Uint16(plain), "object": d.object, "item": d.item})
										if activity.send != nil && activity.notice567("首领掉落了遗迹装备，未拾取也会保留在命运殿堂。") != nil {
											return
										}
									}
								}
								continue
							case 43:
								if activeTrial == nil {
									if send(1, 43, tutorial.PickupRefusal(21).Body) != nil {
										return
									}
									continue
								}
								packets, picked := activeTrial.pickupRelic(plain)
								if !sendRaid(packets) {
									return
								}
								if picked {
									d := activeTrial.relics[activeTrial.completed-1]
									event(map[string]any{"kind": "destiny3_relic_pickup", "role": selected.ID, "run": activeTrial.key, "stage": activeTrial.completed, "object": d.object, "item": d.item})
									if !activeTrial.rules.syncGrowth(store, selected.ID, time.Now(), send, event) {
										return
									}
								} else {
									event(map[string]any{"kind": "destiny3_pickup_rejected", "role": selected.ID, "bytes": len(plain)})
								}
								continue
							case 44:
								if send(1, 44, characters.Refusal()) != nil {
									return
								}
								continue
							case 72:
								reason := "destiny3_exit"
								if destiny3SettledExit567(login567, activeTrial, tutorialSession, selected.ID, plain) {
									reason = "destiny3_settled_exit567"
								}
								if len(plain) >= 2 && len(plain) <= 16 && (send(1, 72, []byte{1, plain[0], plain[1]}) != nil || !returnNormal(reason)) {
									return
								}
								continue
							case 1895, 1897, 1945, 2501, 2502, 2503:
								event(map[string]any{"kind": "destiny3_phase_request", "command": frame.ID, "bytes": len(plain), "role": selected.ID})
								if activeTrial == nil {
									continue
								}
								var phaseErr error
								switch frame.ID {
								case 1897:
									_, phaseErr = gamewire.DecodeDestiny3Choice(plain)
									if phaseErr == nil {
										activity.trialChoice567(trial, plain)
									}
								case 1945:
									seen := trial.seen
									var sent bool
									sent, phaseErr = trial.handleNode(plain, time.Now(), send, event)
									if !sent {
										return
									}
									if phaseErr == nil && trial.seen != seen {
										activity.trialNode567(trial, plain)
									}
								case 1895:
									if trial.continuation != destiny3Undecided {
										continue // a late result must not reopen the five-stage screen
									}
									var reply []byte
									reply, phaseErr = trial.result(plain)
									if phaseErr != nil {
										reply = characters.Refusal()
									}
									if send(1, 1895, reply) != nil {
										return
									}
									event(map[string]any{"kind": "destiny3_result_sent", "role": selected.ID, "run": trial.key, "completed": trial.completed, "earned": trial.earned, "success": phaseErr == nil, "cleared": phaseErr == nil && trial.completed == len(trial.boards)})
								case 2501, 2502, 2503:
									var sent bool
									sent, phaseErr = trial.handleEndless(frame.ID, plain, time.Now(), &activity, send, event)
									if !sent {
										return
									}
								}
								if phaseErr != nil {
									event(map[string]any{"kind": "destiny3_phase_rejected", "role": selected.ID, "command": frame.ID, "run": trial.key, "error": phaseErr.Error()})
								}
								continue
							case 15, 16, 45, 46, 69, 70, 71, 117:
								// Phase-shift actors cannot produce an ordinary boss settlement.
								continue
							}
						}
					}
					if *nativePet567 == "true" && selected != nil && frame.Kind == 1 && (frame.ID == 100 || frame.ID == 102 || frame.ID == 44 && len(plain) >= 3 && plain[2] == 7) {
						ctx := context.Background()
						allowedTown := townSession != nil && !townSession.Transient && !normalGate && !selectorReturnPending && !landingPending && len(deferredBirth) == 0 && (tutorialSession == nil || !tutorialSession.Active)
						seq := binary.LittleEndian.Uint16(frame.Raw[11:13])
						key := fmt.Sprintf("pet567:%s:%d:%d", base, frame.ID, seq)
						var resp []byte
						var petErr error
						switch frame.ID {
						case 102:
							slot, err := petHatchRequest567(plain)
							petErr = err
							if petErr == nil && !allowedTown {
								petErr = fmt.Errorf("pet hatch requires town")
							}
							if petErr == nil {
								resp, petErr = store.HatchPet567(ctx, selected.ID, slot, key, plain)
							}
						case 100:
							slot, name, err := petRenameRequest567(plain)
							petErr = err
							if petErr == nil && !allowedTown {
								petErr = fmt.Errorf("pet rename requires town")
							}
							if petErr == nil {
								resp, petErr = store.UsePetConsumable567(ctx, selected.ID, slot, characters.PetRename567, name, key, plain, []byte{1, plain[0], plain[1], 7}, time.Now())
							}
						case 44:
							slot, ok := petFeedRequest567(plain)
							if !ok {
								petErr = fmt.Errorf("invalid pet food")
							}
							if petErr == nil {
								resp, petErr = store.UsePetConsumable567(ctx, selected.ID, slot, characters.PetFood567, nil, key, plain, petFeedReply567(plain, true), time.Now())
							}
						}
						if petErr != nil {
							resp = []byte{0, 0, 0}
							if frame.ID == 44 {
								resp = petFeedReply567(plain, false)
							}
							event(map[string]any{"kind": "pet_lifecycle_rejected", "command": frame.ID, "error": petErr.Error()})
							if send(1, frame.ID, resp) != nil {
								return
							}
							continue
						}
						if send(1, frame.ID, resp) != nil {
							return
						}
						items, err := store.Items(ctx, selected.ID)
						if err != nil {
							return
						}
						packets, err := creatureSnapshot(items)
						if err != nil || !sendRaid(packets) {
							return
						}
						if frame.ID == 100 {
							pet, err := store.ActiveCreature(ctx, selected.ID)
							if err != nil {
								return
							}
							if pet.Creature != nil {
								label, err := characters.EncodeName(pet.Creature.Name)
								if err != nil {
									return
								}
								if len(label) <= 19 {
									notice := binary.LittleEndian.AppendUint16(nil, uint16(selected.ID))
									notice = binary.LittleEndian.AppendUint32(notice, uint32(len(label)))
									notice = append(notice, label...)
									if send(0, 101, notice) != nil {
										return
									}
								}
							}
						}
						continue
					}
					if cn56 && selected != nil && frame.Kind == 1 && (frame.ID == 17 || frame.ID == 44) {
						if handled, err := megaphone.handle(store, *selected, frame.ID, plain, binary.LittleEndian.Uint16(frame.Raw[11:13]), send); handled {
							if err != nil {
								return
							}
							continue
						}
					}
					if selected != nil && frame.Kind == 1 && destinyDungeon.ID != 0 {
						inDestiny := destiny.owns(tutorialSession, selected.ID)
						shortcut := frame.ID == 17 && destinyShortcut(plain)
						settings := frame.ID == 1896 || frame.ID == 681 && len(plain) >= 4 && binary.LittleEndian.Uint32(plain) == gamewire.DestinyEvent
						if frame.ID == 1944 || shortcut || settings {
							ready := destinyEligible(destinyDungeon, *selected) && townSession != nil && !townSession.Transient &&
								len(deferredBirth) == 0 && !normalGate && nextDungeon == nil && (tutorialSession == nil || !tutorialSession.Active)
							if settings {
								if inDestiny && frame.ID == 681 && len(plain) >= 8 && binary.LittleEndian.Uint32(plain[4:]) == 8 {
									ready = true
								}
								packets, err := destinySettings(store, selected.ID, frame.ID, plain, ready)
								if err != nil {
									event(map[string]any{"kind": "destiny_settings_rejected", "role": selected.ID, "command": frame.ID, "error": err.Error()})
								}
								if !sendRaid(packets) {
									return
								}
								continue
							}
							if shortcut && send(1, 17, []byte{1}) != nil {
								return
							}
							if !ready || !shortcut && len(plain) != 0 {
								if !shortcut && send(1, 16, []byte{0, 4, 0}) != nil {
									return
								}
								if send(0, 12, entryNotice(uint16(selected.ID), entryDenied("命运抉择Ⅱ需要100级以上角色在普通频道城镇中进入。"))) != nil {
									return
								}
								continue
							}
							next, packets, err := enterDestiny(store, destinyDungeon, *selected, townSession)
							if err != nil {
								event(map[string]any{"kind": "destiny_entry_rejected", "role": selected.ID, "error": err.Error()})
								if !shortcut && send(1, 16, []byte{0, 4, 0}) != nil {
									return
								}
								if send(0, 12, entryNotice(uint16(selected.ID), err)) != nil {
									return
								}
								continue
							}
							destiny, tutorialSession = next, next.scene
							tutorialSession.Gameplay, tutorialSession.RandomOptions = &gameplay, &randomOptions
							normalGate, selectorReturnPending, dungeonWornRefreshPending = true, false, false
							lastExit = recentDungeonExit{}
							event(map[string]any{"kind": "destiny_entered", "role": selected.ID, "dungeon": destinyDungeon.ID, "map": tutorialSession.Room.ID, "shortcut": shortcut})
							if !sendRaid(packets) {
								return
							}
							continue
						}
						if inDestiny {
							switch frame.ID {
							case 39, 44, 1895, 1897, 1945:
								packets, err := destiny.handle(frame.ID, plain)
								if err != nil {
									event(map[string]any{"kind": "destiny_rejected", "role": selected.ID, "command": frame.ID, "error": err.Error()})
								} else if frame.ID == 1895 || frame.ID == 1945 {
									event(map[string]any{"kind": "destiny_progress", "role": selected.ID, "command": frame.ID, "completed": destiny.stage, "earned": destiny.earned, "chests": destiny.chests})
								}
								if !sendRaid(packets) {
									return
								}
								continue
							case 72:
								if len(plain) >= 2 && len(plain) <= 16 {
									if send(1, 72, []byte{1, plain[0], plain[1]}) != nil || !returnNormal("destiny_exit") {
										return
									}
								}
								continue
							case 15, 16, 45, 46, 69, 70, 71, 117:
								// Event 4171 uses C1945/C1895, not normal boss rewards or cards.
								continue
							}
						}
					}
					if selected != nil && townSession != nil && frame.Kind == 1 && course != nil && raids.enabled(c.Type) && (conquest.handles(frame.ID, plain) || course.worldBoss != nil && frame.ID >= 2350 && frame.ID <= 2353 || course.dream != nil && frame.ID == 2282) {
						if !conquestRequest(frame.ID, plain) {
							return
						}
						continue
					}
					if selected != nil && townSession != nil && frame.Kind == 1 && raids.enabled(c.Type) && course == nil && raid.rule.Raid == 0 && legion.handles(frame.ID) {
						if !legionRequest(frame.ID, plain) {
							return
						}
						continue
					}
					if selected != nil && townSession != nil && frame.Kind == 1 && raid.rule.Raid == 14 && raid.roster.State == 2 && frame.ID == 2369 {
						// Party markers can point at a valid dungeon too. Acknowledge
						// them at camp as well as in battle, without moving the actor.
						if !sendRaid([]gamewire.RaidPacket{gamewire.DiregieMoveAck(frame.ID, true)}) {
							return
						}
						continue
					}
					if selected != nil && townSession != nil && frame.Kind == 1 && raid.rule.Raid == 14 && (frame.ID == 2366 || frame.ID == 2367) {
						next, packets, err := raid.diregieTravel(time.Now(), &run, townSession, tutorialSession, frame.ID, plain)
						if err != nil {
							event(map[string]any{"kind": "diregie_travel_rejected", "role": selected.ID, "command": frame.ID, "node": gamewire.DiregieNode(frame.ID, plain), "stage": run.stage, "length": len(plain), "error": err.Error()})
							packets = []gamewire.RaidPacket{gamewire.DiregieMoveAck(frame.ID, false), {ID: 12, Body: entryNotice(uint16(selected.ID), err)}}
						} else {
							installRaidScene(next)
							event(map[string]any{"kind": "diregie_entered", "role": selected.ID, "difficulty": raid.roster.Request.Difficulty(), "stage": run.stage, "node": raid.location, "command": frame.ID, "dungeon": next.Dungeon.ID, "map": next.Room.ID, "actors": len(next.Room.Monsters), "boss": next.Room.Monsters[0].Template})
						}
						if !sendRaid(packets) {
							return
						}
						continue
					}
					if selected != nil && townSession != nil && frame.Kind == 1 && raid.judgmentCommand(frame.ID) {
						from := raid.location
						next, packets, err := raid.judgmentTravel(time.Now(), &run, townSession, tutorialSession, frame.ID, plain)
						if err != nil {
							event(map[string]any{"kind": "judgment_travel_rejected", "role": selected.ID, "phase": raid.battle.board.Phase, "location": from, "command": frame.ID, "error": err.Error()})
							if frame.ID == 2367 && send(1, 2367, []byte{0}) != nil {
								return
							}
							if frame.ID == 2089 && send(1, 2089, []byte{0, 4, 0}) != nil {
								return
							}
							if send(0, 12, entryNotice(uint16(selected.ID), err)) != nil {
								return
							}
							continue
						}
						if next != nil {
							installRaidScene(next)
							event(map[string]any{"kind": "judgment_entered", "role": selected.ID, "phase": raid.battle.board.Phase, "location": raid.location, "dungeon": next.Dungeon.ID, "map": next.Room.ID, "actors": len(next.Room.Monsters)})
						} else if raid.atCamp && tutorialSession != nil {
							clearSoloScene()
							event(map[string]any{"kind": "judgment_retreat", "role": selected.ID, "phase": raid.battle.board.Phase, "location": from, "command": frame.ID})
						}
						if !sendRaid(packets) {
							return
						}
						continue
					}
					if selected != nil && townSession != nil && frame.Kind == 1 && raid.roster.State == 2 && tutorialSession != nil && tutorialSession.Raid && len(run.stages) > 0 {
						retreat := frame.ID == 42 && len(plain) == 0 || frame.ID == 72 && gamewire.IsMichaelaRetreat(plain)
						if tutorialSession.RaidRoomCleared && (retreat || frame.ID == 46 || frame.ID == 2367) {
							if frame.ID == 72 {
								if !sendRaid([]gamewire.RaidPacket{gamewire.MichaelaRetreatAck()}) {
									return
								}
							} else if send(1, frame.ID, []byte{1}) != nil {
								return
							}
							if retreat {
								run.nextAt = time.Now()
							}
							continue
						}
						if retreat && (raid.rule.Raid != 15 || run.stage > 0) {
							packets, err := raid.retreatSolo(tutorialSession, townSession, &run, frame.ID, plain)
							if err != nil {
								if send(0, 12, entryNotice(uint16(selected.ID), err)) != nil {
									return
								}
								continue
							}
							event(map[string]any{"kind": "raid_retreat", "role": selected.ID, "raid": run.content, "stage": run.stage})
							clearSoloScene()
							if !sendRaid(packets) {
								return
							}
							continue
						}
						if raid.rule.Raid != 15 || run.stage > 0 {
							switch frame.ID {
							case 2366, 2367, 2369, 2370, 2371, 2468, 2469, 2470:
								if send(1, frame.ID, []byte{1}) != nil {
									return
								}
								continue
							}
						}
					}
					if selected != nil && townSession != nil && frame.Kind == 1 && raid.rule.Raid == 15 && raid.battle == nil && raids.enabled(c.Type) && raid.roster.State == 2 && run.stage == 0 &&
						(frame.ID == 2367 || raid.location != 0 && (frame.ID == 42 || frame.ID == 46 || frame.ID == 72) || raid.atCamp && frame.ID == 72 && gamewire.IsMichaelaRetreat(plain)) {
						fromNode := raid.location
						wasDead := tutorialSession.PlayerDead()
						stages := raid.michaelaStages()
						next, packets, travelErr := raid.travel(time.Now(), tutorialSession, townSession, michaelaHome, stages, frame.ID, plain)
						if travelErr != nil {
							event(map[string]any{"kind": "michaela_travel_rejected", "command": frame.ID, "role": selected.ID, "error": travelErr.Error()})
							if frame.ID == 2367 && send(1, 2367, []byte{0}) != nil {
								return
							}
							if frame.ID == 72 {
								travelErr = entryDenied("当前无法撤退，请等待地图加载完成后重试。")
							}
							if send(0, 12, entryNotice(uint16(selected.ID), travelErr)) != nil {
								return
							}
							continue
						}
						if next != nil {
							installRaidScene(next)
							if next.Dungeon.ID == michaelaHome.ID {
								run.stages = nil
							} else {
								run.chooseMichaela(next.Dungeon, raid.course)
								packets = append(packets, run.stagePacket())
							}
							event(map[string]any{"kind": "michaela_room_selected", "role": selected.ID, "location": raid.location, "dungeon": next.Dungeon.ID, "map": next.Room.ID})
						} else if raid.atCamp && fromNode != 0 {
							run.stages = nil
							tutorialSession = nil
							normalGate, selectorReturnPending, dungeonWornRefreshPending = false, false, false
							autoCardAt = time.Time{}
							event(map[string]any{"kind": "michaela_retreat", "role": selected.ID, "group": raid.roster.Key, "from": fromNode, "dead": wasDead, "area": townSession.Position.Area})
						}
						if !sendRaid(packets) {
							return
						}
						continue
					}
					if selected != nil && townSession != nil && frame.Kind == 1 && raids.enabled(c.Type) && raid.rule.Raid != 0 && raid.handles(frame.ID) {
						role := *selected
						var packets []gamewire.RaidPacket
						var raidErr error
						inRaid := tutorialSession != nil && tutorialSession.Active && tutorialSession.Raid
						leaving := frame.ID == 657 && raid.roster.Key != 0
						if frame.ID == 656 || frame.ID == 2089 || frame.ID == 658 {
							if (normalGate || tutorialSession != nil && tutorialSession.Active) && !inRaid || nextDungeon != nil || landingPending || selectorReturnPending {
								raidErr = entryDenied("请在当前攻坚频道的城镇中操作。")
							} else if items, err := store.Items(context.Background(), selected.ID); err != nil {
								raidErr = err
							} else {
								role.Fame, _ = wornFameForRole567(role.ID, items, role.Level)
								selected.Fame, townSession.Role.Fame = role.Fame, role.Fame
							}
						}
						if raidErr == nil && (frame.ID == 2089 || frame.ID == 658) && raid.roster.Key != 0 {
							if !raid.roster.Request.MichaelaJudgment() && len(solo.raidPool(raid.roster)) == 0 {
								raidErr = entryDenied("当前模式缺少奖励数据，已保留攻坚队。")
							}
						}
						if raidErr == nil {
							var resumed *tutorial.Session
							resumed, packets, raidErr = raid.handleSolo(time.Now(), c, michaelaHome, role, townSession, frame.ID, plain, &run)
							if resumed != nil {
								installRaidScene(resumed)
							}
						}
						if raidErr != nil {
							request := raid.roster.Request
							if frame.ID == 656 {
								request, _ = gamewire.DecodeRaidCreate(plain)
							}
							event(map[string]any{"kind": "raid_request_rejected", "difficulty": request.Difficulty(), "options": request.Options, "channel_type": c.Type, "raid": raid.rule.Raid, "command": frame.ID, "role": selected.ID, "error": raidErr.Error()})
							failure := []byte{0, 4, 0}
							if frame.ID == 661 {
								failure = gamewire.RaidFormationResponse(false)
							}
							if frame.ID != 825 && frame.ID != 650 && send(1, frame.ID, failure) != nil {
								return
							}
							if send(0, 12, entryNotice(uint16(selected.ID), raidErr)) != nil {
								return
							}
							continue
						}
						if leaving {
							if raid.returnToRecruitment(townSession) && !inRaid {
								packets = append(packets, michaelaTownPackets(townSession.Role, townSession.Position, false)...)
							}
							run = soloRun{}
						}
						if inRaid && leaving {
							if !sendRaid(exitSolo(tutorialSession, townSession, false)) {
								return
							}
							tutorialSession = nil
							normalGate = false
							dungeonWornRefreshPending = false
						}
						if !sendRaid(packets) {
							return
						}
						event(map[string]any{"kind": "raid_request_handled", "difficulty": raid.roster.Request.Difficulty(), "options": raid.roster.Request.Options, "hp_scale_percent": raid.roster.Request.HPScalePercent(), "channel_type": c.Type, "raid": raid.rule.Raid, "command": frame.ID, "role": selected.ID, "state": raid.roster.State, "group": raid.roster.Key, "area": raid.roster.Area, "party": raid.roster.Party})
						continue
					}
					if selected != nil && frame.ID == 1417 && frame.Kind == 1 {
						if silentScene.observe(questSession, tutorialSession, plain) {
							event(map[string]any{"kind": "silent_truth_movie_end", "role": selected.ID})
						}
						if tutorialSession != nil && silentTruthScene != nil && tutorialSession.Dungeon.QuestID == catalog.EpilogueQuest567 {
							if ok, e := tutorialSession.ObserveEpilogueMovie567(plain); e != nil {
								event(map[string]any{"kind": "epilogue_movie_error", "error": e.Error()})
							} else if ok {
								event(map[string]any{"kind": "epilogue_movie_end", "map": tutorialSession.Room.ID})
								if questSession != nil && questSession.Dirty {
									pk, err := questSession.Refresh()
									if err != nil {
										return
									}
									for _, p := range pk {
										if send(p.Kind, p.ID, p.Body) != nil {
											return
										}
									}
								}
							}
						}
						if storyScene.observe(questSession, tutorialSession, plain) {
							event(map[string]any{"kind": "early_story_scene_movie_end", "role": selected.ID, "movie": catalog.Story21029Movie})
						}
						// CINEMATIC_SCENE_SKIP is fire-and-forget in the current
						// EXE: registrations-all has no class-1 receive handler.
						// Never echo this command; the prior [0,3] reply was
						// interpreted as an unrelated state and caused the crash.
						event(map[string]any{"kind": "cinematic_scene_skip_observed", "request_hex": fmt.Sprintf("%x", plain), "reply": "none"})
						continue
					}
					if cn567 && frame.Kind == 1 && selected != nil && townSession != nil && questSession != nil &&
						(tutorialSession == nil || !tutorialSession.Active) &&
						(townSession.Position.Town == catalog.Ascension567Town && (frame.ID == 35 || frame.ID == 36 || frame.ID == 1418) ||
							frame.ID == 36 && len(plain) >= 4 && binary.LittleEndian.Uint32(plain) == catalog.Ascension567Town) {
						var packets []world.Packet
						var err error
						if c.Type != 22 || normalGate || selectorReturnPending || landingPending || nextDungeon != nil ||
							raid.roster.Key != 0 || len(deferredBirth) != 0 {
							err = fmt.Errorf("invalid prelude channel or session")
						} else if ascensionRetry567(townSession, frame.ID, plain, questSession) {
							if send(1, 36, []byte{1}) != nil || !startPrelude() {
								return
							}
							continue
						} else {
							packets, err = ascensionTown567(townSession, frame.ID, plain)
						}
						if err != nil {
							event(map[string]any{"kind": "ascension_town_rejected", "role": selected.ID, "command": frame.ID, "error": err.Error()})
							if frame.ID == 36 {
								if r, e := gamewire.DecodeAreaChange(plain); e == nil && send(1, 36, gamewire.AreaFailure(4, r.Town, r.Area)) != nil {
									return
								}
							}
							continue
						}
						for _, p := range packets {
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
						}
						updates, err := ascensionPosition567(questSession)
						if err != nil {
							event(map[string]any{"kind": "quest_position_error", "error": err.Error()})
						}
						for _, p := range updates {
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
							event(map[string]any{"kind": p.Name, "command": p.ID, "plain_bytes": len(p.Body)})
						}
						if frame.ID != 35 {
							event(map[string]any{"kind": "ascension_town_move", "role": selected.ID, "town": townSession.Position.Town, "area": townSession.Position.Area})
						}
						continue
					}
					if selected != nil && townSession != nil && frame.ID == 1418 && (tutorialSession == nil || !tutorialSession.Active) {
						packets, err := previousEventTown(destiny3Enabled, road, townSession, plain)
						if err != nil {
							event(map[string]any{"kind": "previous_village_rejected", "error": err.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							continue
						}
						for _, p := range packets {
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
						}
						if questSession != nil {
							if err = questSession.SettlePosition(); err != nil {
								event(map[string]any{"kind": "quest_position_error", "error": err.Error()})
							} else if updates, e := questSession.ResumeEarlyStoryRanges567(); e != nil {
								event(map[string]any{"kind": "early_story_range_error", "error": e.Error()})
							} else {
								for _, p := range updates {
									if send(p.Kind, p.ID, p.Body) != nil {
										return
									}
									event(map[string]any{"kind": p.Name, "command": p.ID})
								}
							}
						}
						event(map[string]any{"kind": "previous_village_sent", "role": selected.ID, "position": townSession.Position})
						continue
					}
					if cn567 && c.Type == 22 && frame.Kind == 1 && frame.ID == 72 && ascensionExitAction567(plain) &&
						selected != nil && townSession != nil && questSession != nil && questSession.World == townSession && selected.ID == questSession.Role.ID {
						// The 56.7 client repeats the exit about ten times per second
						// until acknowledged. A queued repeat must not replay C34.
						if tutorialSession == nil && preludeReturned == questSession && time.Now().Before(preludeReturnedUntil) {
							if send(1, 72, []byte{1, 1, 2}) != nil {
								return
							}
							continue
						}
						if ownsAscension567(tutorialSession, questSession) {
							packets, err := ascensionReturn567(tutorialSession, questSession, plain)
							if err != nil {
								event(map[string]any{"kind": "ascension_cinematic_interrupted", "role": selected.ID, "map": tutorialSession.Room.ID, "error": err.Error()})
							} else {
								event(map[string]any{"kind": "ascension_cinematic_result", "role": selected.ID, "position": townSession.Position})
							}
							for _, p := range packets {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
								event(map[string]any{"kind": p.Name, "role": selected.ID, "command": p.ID})
							}
							tutorialSession = nil
							normalGate, selectorReturnPending, dungeonWornRefreshPending = false, false, false
							lastExit.record(time.Now(), townSession)
							preludeReturned, preludeReturnedUntil = questSession, time.Now().Add(3*time.Second)
							if err != nil && send(0, 12, entryNotice(uint16(selected.ID), entryDenied("登仙录未结算，请通过赛丽亚的区域移动重试。"))) != nil {
								return
							}
							continue
						}
					}
					if frame.ID == 72 && selected != nil && tutorialSession != nil && tutorialSession.Normal && tutorialSession.Completed && !tutorialSession.Active && len(plain) >= 3 && plain[0] == 1 && plain[1] == 3 {
						// 结果窗“开始下个任务”(146e620d0(win,3,1))总是先由 1449f50a0 发 {1,1,1} 或
						// {1,2,1},再发 {1,3,1}。v71 实测(06:56:29Z,副本 1000)客户端本地路线无下一张时
						// 第一条就是 {1,2,1},服务端已按返回城镇结束会话;这条只需应答,不再进入结算。
						body := []byte{1, plain[0], plain[1]}
						if tutorialSession.Order != nil {
							body = gamewire.OrderNavigation(3)
						}
						if send(1, 72, body) != nil {
							return
						}
						event(map[string]any{"kind": "result_action_ack_after_return", "role": selected.ID})
						continue
					}
					if frame.ID == 2423 && entryCombatRefreshPending && wornRefreshPending && len(deferredBirth) == 0 && selected != nil && townSession != nil && (tutorialSession == nil || !tutorialSession.Active) {
						// 登录后第一条战斗力更新请求:城镇/赛丽亚房间场景已就绪,比较表已重建。
						entryCombatRefreshPending = false
						if !refreshWorn("worn_refreshed_after_combat_value_update", map[string]any{"position": townSession.Position}) {
							return
						}
						// The ready request already triggered delivery. Do not repeat
						// the same entry refresh 2.5 seconds later; CMD35 remains intact.
						if actorDetailRefreshed || !avatarActorDetailRefresh {
							wornFallbackAt = time.Time{}
						}
					}
					if marriageRules != nil && selected != nil && frame.ID == 36 {
						if req, e := gamewire.DecodeAreaChange(plain); e == nil && req.Town == 101 && req.Area == 0 {
							relation, e := store.Marriage(context.Background(), selected.ID)
							if e != nil || relation.State != 4 {
								if send(1, 36, gamewire.AreaFailure(4, req.Town, req.Area)) != nil {
									return
								}
								continue
							}
						}
					}
					if login567 && selected != nil && frame.Kind == 1 && frame.ID == 2262 {
						pp, err := teleportVisual.depart(store, decorationSkinCatalog, selected.ID, townSession, plain, medicineTown(), time.Now())
						if err != nil {
							event(map[string]any{"kind": "town_teleport_depart_rejected", "role": selected.ID, "error": err.Error()})
							if send(1, frame.ID, characters.Refusal()) != nil {
								return
							}
						} else {
							for _, p := range pp {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
								event(map[string]any{"kind": p.Name, "role": selected.ID, "position": townSession.Position})
							}
						}
						continue
					}
					if selected != nil && townSession != nil && (frame.ID == 35 || frame.ID == 36) && (tutorialSession == nil || !tutorialSession.Active) {
						if landingPending && frame.ID == 36 {
							r, err := gamewire.DecodeAreaChange(plain)
							route := tutorialSession.Route
							if err != nil || r.Town != route.Town || r.Area != route.Area || r.X != route.X || r.Y != route.Y {
								event(map[string]any{"kind": "tutorial_return_request_rejected", "request_hex": fmt.Sprintf("%x", plain)})
								continue
							}
							if send(1, 36, []byte{1}) != nil {
								return
							}
							for _, p := range townSession.Placement() {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
							}
							landingPending = false
							if login567 && journal567 != nil && selected.Mode == characters.CharacterModeOdyssey && !syncOdysseyTown() {
								return
							}
							qp, err := questSession.Refresh()
							if err != nil {
								return
							}
							for _, p := range qp {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
							}
							event(map[string]any{"kind": "tutorial_landed_at_source_town", "position": townSession.Position})
							continue
						}
						if frame.ID == 35 && wornRefreshPending && len(deferredBirth) == 0 {
							// 第一条城镇位置更新只在场景激活后出现,此时比较表已被清空重建。
							wornRefreshPending = false
							if !refreshWorn("worn_refreshed_after_town_activation", map[string]any{"position": townSession.Position}) {
								return
							}
							// 客户端图鉴管理器每次登录都是空的,落城就绪后主动补发一次
							// NOTI1331,保证重登后已登记的格位依然点亮。
							if !syncStarShards567("after_town_activation") || !adventureNotify("after_town_activation") {
								return
							}
						}
						if frame.ID == 36 {
							r, e := gamewire.DecodeAreaChange(plain)
							if e == nil && townSession.Transient && !normalGate && nextDungeon == nil && (raids.arrivalReport(c.Type, townSession.Position, r) || weiyangRules567 != nil && c.Type == 69 && weiyangArrival567(channelTownTable, townSession.Position, r)) {
								if r.Flag == 0 && send(1, 36, []byte{1}) != nil {
									return
								}
								if login567 && weaponSkinLobby.confirmArrival(raids, c.Type, selected.ID, townSession, r) {
									event(map[string]any{"kind": "weapon_skin_lobby_confirmed", "role": selected.ID, "channel_type": c.Type, "town": r.Town, "area": r.Area})
								}
								event(map[string]any{"kind": "raid_arrival_confirmed", "role": selected.ID, "channel_type": c.Type, "town": r.Town, "area": r.Area})
								continue
							}
							if e == nil && login567 && !normalGate && nextDungeon == nil {
								if code := partyPortalGate567(c, raids, course, &conquest, &raid, &legion, solo.legions, selected, townSession, r, plain); code != 0 {
									event(map[string]any{"kind": "party_portal_gate567", "role": selected.ID, "channel_type": c.Type, "town": r.Town, "area": r.Area, "code": code})
									if send(1, 36, gamewire.AreaFailure(code, r.Town, r.Area)) != nil {
										return
									}
									continue
								}
							}
							if e == nil && !r.IsCurrentAreaSentinel() && (!weiyangTownAllowed567(*weiyangSelectOpt == "true", c.Type, r.Town) || !raids.allowTown(c.Type, r.Town) || !course.areaAllowed(&conquest, r.Area) ||
								cn567 && r.Town == catalog.Destiny3Town && (!destiny3Enabled || c.Type != 22) ||
								r.Town == catalog.CloisterTown && (c.Type != 22 || cloister.Current(time.Now()) == nil)) {
								event(map[string]any{"kind": "raid_wrong_channel", "role": selected.ID, "channel_type": c.Type, "town": r.Town})
								if send(1, 36, gamewire.AreaFailure(4, r.Town, r.Area)) != nil {
									return
								}
								continue
							}
							if e == nil && !normalGate && nextDungeon == nil && selected != nil {
								plain = raid.lobbyLanding(c, selected.ID, townSession, r, plain)
							}
						}
						if login567 && frame.ID == 36 && selected.Mode == characters.CharacterModeOdyssey && (tutorialSession == nil || !tutorialSession.Active) {
							if r, e := gamewire.DecodeAreaChange(plain); e == nil {
								if pp, handled, err := play.move(townSession, r); handled {
									if err != nil {
										event(map[string]any{"kind": "odyssey_move_rejected", "error": err.Error(), "town": r.Town, "area": r.Area})
										if send(1, 36, gamewire.AreaFailure(4, r.Town, r.Area)) != nil || send(0, 12, entryNotice(uint16(selected.ID), entryDenied(err.Error()))) != nil {
											return
										}
									} else {
										selectorReturnPending = false
										normalGate = false
										for _, p := range pp {
											if send(p.Kind, p.ID, p.Body) != nil {
												return
											}
										}
										if play.firstGate(townSession) && !arrive567() {
											return
										}
										if questSession != nil {
											if e := questSession.SettlePosition(); e != nil {
												event(map[string]any{"kind": "quest_position_error", "error": e.Error()})
											}
										}
										event(map[string]any{"kind": "odyssey_moved", "role": selected.ID, "position": townSession.Position})
									}
									continue
								}
							}
						}
						priorTown, priorArea := townSession.Position.Town, townSession.Position.Area
						priorTownActivated := townActivationConfirmed
						packets, err := handleEventTown(destiny3Enabled, road, townSession, frame.ID, plain)
						if err != nil {
							event(map[string]any{"kind": "town_request_rejected", "command": frame.ID, "error": err.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							if frame.ID == 36 {
								r, e := gamewire.DecodeAreaChange(plain)
								if e == nil {
									if send(1, 36, gamewire.AreaFailure(4, r.Town, r.Area)) != nil {
										return
									}
								}
							}
							continue
						}
						// A valid ordinary town move after C35 proves the prior dungeon
						// selector return completed even when the client omits final C15.
						// Otherwise N23 resets townActivationConfirmed while stale
						// selectorReturnPending still blocks medicine/imprint in Seria.
						if login567 && frame.Kind == 1 && frame.ID == 36 {
							accepted := false
							for _, p := range packets {
								accepted = accepted || (p.Kind == 1 && p.ID == 36 && len(p.Body) == 1 && p.Body[0] == 1 && p.Name == "town_change_ack")
							}
							safe := !townSession.Transient && townSession.Role.ID == selected.ID && !normalGate && !landingPending && nextDungeon == nil && raid.roster.Key == 0 && raid.rule.Raid == 0 && len(deferredBirth) == 0
							moved := priorTown != townSession.Position.Town || priorArea != townSession.Position.Area
							if completeSelectorReturnOnTownMove567(&selectorReturnPending, priorTownActivated, safe, moved, accepted) {
								event(map[string]any{"kind": "selector_return_finalized_by_town_move", "role": selected.ID, "town": townSession.Position.Town, "area": townSession.Position.Area})
							}
						}
						for _, p := range packets {
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
							event(map[string]any{"kind": p.Name, "command": p.ID, "position": townSession.Position})
						}
						if login567 && frame.Kind == 1 && frame.ID == 36 {
							pp, e := teleportVisual.arrive(store, decorationSkinCatalog, selected.ID, townSession, priorTown, priorArea, plain, packets)
							if e != nil {
								event(map[string]any{"kind": "town_teleport_visual_error", "role": selected.ID, "error": e.Error()})
							} else {
								for _, p := range pp {
									if send(p.Kind, p.ID, p.Body) != nil {
										return
									}
									event(map[string]any{"kind": p.Name, "role": selected.ID, "position": townSession.Position})
								}
							}
						}
						if login567 && frame.Kind == 1 && frame.ID == 35 && townSession.Transient && !normalGate && !landingPending && nextDungeon == nil && (tutorialSession == nil || !tutorialSession.Active) {
							weaponSkinLobby.confirmPosition(raids, c.Type, selected.ID, townSession)
						}
						if login567 && frame.Kind == 1 && frame.ID == 35 && !townActivationConfirmed && !townSession.Transient && townSession.Role.ID == selected.ID {
							townActivationConfirmed = true
							if err := sendAchievementLoginSync(compatOpEnv{store: store, role: selected, send: send, event: event}); err != nil {
								return
							}
							event(map[string]any{"kind": "town_activation_confirmed_567", "role": selected.ID, "selector_pending": selectorReturnPending})
							if oathRules != nil && !sendOath(selected.ID, nil) {
								return
							}
							if selectorReturnPending && artifactSession.outfit.role == selected.ID && artifactReturnReady567(selectorReturnPending, townActivationConfirmed, normalGate, landingPending, nextDungeon != nil) {
								items, e := store.Items(context.Background(), selected.ID)
								if e != nil {
									return
								}
								visible, e := gamewire.UserInfoBasic565WithEquipment(uint16(selected.ID), selected.Name, selected.Profession, selected.PackedGrowth(), selected.Level, validatedMigratedLooks(items))
								if e != nil || send(0, 2, visible) != nil {
									return
								}
							}
						}
						if login567 && frame.Kind == 1 && !townSession.Transient && len(deferredBirth) == 0 && townSession.Role.ID == selected.ID && !normalGate && nextDungeon == nil {
							if err := village.arrive(dnlEntryEnv(store, selected, send, event), townSession.Position, frame.ID, plain, time.Now()); err != nil {
								event(map[string]any{"kind": "dnl_arrival_error", "role": selected.ID, "error": err.Error()})
							}
						}
						if login567 && frame.ID == 36 && play.firstGate(townSession) && !arrive567() {
							return
						}
						if questSession != nil {
							if err = questSession.SettlePosition(); err != nil {
								event(map[string]any{"kind": "quest_position_error", "error": err.Error()})
							} else if updates, e := questSession.ResumeEarlyStoryRanges567(); e != nil {
								event(map[string]any{"kind": "early_story_range_error", "error": e.Error()})
							} else {
								for _, p := range updates {
									if send(p.Kind, p.ID, p.Body) != nil {
										return
									}
									event(map[string]any{"kind": p.Name, "command": p.ID})
								}
							}
						}
					}
					if (frame.ID == 35 || frame.ID == 36) && frame.Kind == 1 && (!startStory21029() || !startSilentTruth()) {
						return
					}
					if selected != nil && townSession != nil && frame.ID == 1418 && (tutorialSession == nil || !tutorialSession.Active) {
						packets, err := previousEventTown(destiny3Enabled, road, townSession, plain)
						if err != nil {
							event(map[string]any{"kind": "previous_village_rejected", "error": err.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							continue
						}
						for _, packet := range packets {
							if send(packet.Kind, packet.ID, packet.Body) != nil {
								return
							}
						}
						if questSession != nil {
							questSession.World = townSession
							if err = questSession.SettlePosition(); err != nil {
								event(map[string]any{"kind": "quest_position_error", "error": err.Error()})
							} else if updates, e := questSession.ResumeEarlyStoryRanges567(); e != nil {
								event(map[string]any{"kind": "early_story_range_error", "error": e.Error()})
							} else {
								for _, p := range updates {
									if send(p.Kind, p.ID, p.Body) != nil {
										return
									}
									event(map[string]any{"kind": p.Name, "command": p.ID})
								}
							}
						}
						event(map[string]any{"kind": "previous_village_sent", "role": selected.ID, "position": townSession.Position})
						continue
					}
					if selected != nil && isStorySkipCommand(frame.Kind, frame.ID) {
						inTown := townSession != nil && !townSession.Transient && !normalGate && !selectorReturnPending &&
							!landingPending && nextDungeon == nil && len(deferredBirth) == 0 && (tutorialSession == nil || !tutorialSession.Active)
						packets, ids, err := skipGate.handle(time.Now(), questSession, inTown, frame.ID, plain)
						if err != nil {
							event(map[string]any{"kind": "story_skip_rejected", "command": frame.ID, "role": selected.ID, "bytes": len(plain), "committed": len(ids), "error": err.Error()})
							if frame.ID == clearQuestTicket && send(1, frame.ID, characters.Refusal()) != nil {
								return
							}
							message := "主线任务未变更，请在城镇确认等级和任务进度后重试。"
							if len(ids) > 0 {
								message = "主线已完成，刷新任务列表失败，请重新选择角色。"
							}
							if p, e := gamewire.SystemNotice(uint16(selected.ID), message); e == nil && send(0, 12, p) != nil {
								return
							}
							continue
						}
						if frame.ID == requestQuestAutoSkip {
							selected.Level = questSession.Role.Level
							event(map[string]any{"kind": "story_skipped", "command": frame.ID, "role": selected.ID, "completed": len(ids), "level": selected.Level})
						}
						for _, p := range packets {
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
							event(map[string]any{"kind": p.Name, "command": p.ID, "plain_bytes": len(p.Body)})
						}
						continue
					}
					if selected != nil && questSession != nil && frame.ID >= 31 && frame.ID <= 34 {
						if frame.ID == 33 && tutorialSession != nil && tutorialSession.Active && tutorialSession.Dungeon.TrainingRoom {
							// Practice-room map changes are never quest progress.
							continue
						}
						skipGate = storySkipGate{}
						if frame.ID == 31 && questSession.Role.ID == selected.ID {
							questSession.Role.Fame = selected.Fame
						}
						previousLevel := questSession.Role.Level
						questSession.InDungeon = tutorialSession != nil && tutorialSession.Active
						var packets []quest.Packet
						var err error
						qid, _ := gamewire.QuestID(frame.ID, plain)
						preludeDone := cn567 && frame.Kind == 1 && frame.ID == 33 && qid == ascensionIntro567 && tutorialSession != nil && tutorialSession.CinematicOnly
						if preludeDone && ascensionMidScene567(tutorialSession, questSession, plain) {
							ack := ascensionProgressAck567()
							if send(ack.Kind, ack.ID, ack.Body) != nil {
								return
							}
							event(map[string]any{"kind": "ascension_scene_progress", "role": selected.ID, "map": tutorialSession.Room.ID})
							continue
						}
						if latePrelude && tutorialSession == nil && c.Type == 22 && !normalGate &&
							!selectorReturnPending && !landingPending && nextDungeon == nil && raid.roster.Key == 0 && len(deferredBirth) == 0 {
							packets, err = settleAscension567(questSession)
						} else if silentTruthScene != nil && frame.Kind == 1 && frame.ID == 33 && qid == catalog.SilentTruthQuest567 {
							packets, err = silentScene.confirm(questSession, tutorialSession, plain)
						} else if story21029Scene != nil && frame.Kind == 1 && frame.ID == 33 && qid == catalog.Story21029Quest {
							packets, err = storyScene.confirm(questSession, tutorialSession, plain)
						} else if preludeDone {
							packets, err = finishAscension567(tutorialSession, questSession, plain)
						} else if cn567 && qid >= ascensionIntro567 && qid <= 26609 && (frame.Kind != 1 || c.Type != 22 ||
							normalGate || selectorReturnPending || landingPending || nextDungeon != nil || raid.roster.Key != 0 || len(deferredBirth) > 0) {
							err = fmt.Errorf("登仙录任务需要在普通频道进行。")
						} else {
							packets, err = questSession.Handle(frame.ID, plain)
						}
						if err != nil {
							event(map[string]any{"kind": "quest_request_rejected", "command": frame.ID, "error": err.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							if send(1, frame.ID, []byte{0, 19, 0}) != nil {
								return
							}
							continue
						}
						// Quest completion can level the role. Keep subsequent actions
						// on this connection in sync with the stored XP and town state.
						if frame.ID == 34 {
							selected.Level = questSession.Role.Level
							if cn567 && len(plain) >= 4 && binary.LittleEndian.Uint16(plain[2:]) == 26609 {
								activity.claimAscension567(qc.Source.Checksum)
							}
						}
						expertChanged, slotChanged := false, false
						for _, p := range packets {
							expertChanged = expertChanged || p.Name == "expert_profession_changed"
							slotChanged = slotChanged || p.Name == "equipment_slot_unlocked"
						}
						if expertChanged || (questSession.Role.Awakening != 0 && previousLevel != questSession.Role.Level) ||
							login567 && catalog.CrossedDecemberGrant567(questSession.Role.Profession, questSession.Role.Growth, previousLevel, questSession.Role.Level) {
							var info []byte
							currentSkillTrees, info, err = loadRoleSkillTrees(store, questSession.Role, starter, gameplay, hotbar)
							if err != nil {
								event(map[string]any{"kind": "skill_refresh_error", "error": err.Error()})
								return
							}
							if send(0, 19, info) != nil {
								return
							}
							for i := range packets {
								if expertChanged && packets[i].Kind == 1 && packets[i].ID == 34 {
									b := packets[i].Body
									packets[i].Body, err = gamewire.ExpertQuestFinished(binary.LittleEndian.Uint16(b[1:]), binary.LittleEndian.Uint32(b[4:]), currentSkillTrees)
									if err != nil {
										return
									}
								}
							}
						}
						for _, p := range packets {
							if login567 && p.Name == "expert_profession_changed" && p.Kind == 0 && p.ID == 2 {
								items, e := store.Items(context.Background(), selected.ID)
								if e != nil {
									return
								}
								// The legacy quest packet is a 55.9 actor shape. Publish
								// the current role's proper common actor body instead;
								// the native writer inserts the exact saved profession.
								b, e := gamewire.UserInfoBasic565WithEquipment(uint16(selected.ID), selected.Name, selected.Profession, selected.PackedGrowth(), selected.Level, validatedMigratedLooks(items))
								if e != nil || send(0, 2, b) != nil {
									return
								}
								event(map[string]any{"kind": p.Name, "command": 2, "plain_bytes": len(b), "layout": "56.7"})
								continue
							}
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
							event(map[string]any{"kind": p.Name, "command": p.ID, "plain_bytes": len(p.Body)})
						}
						if qid == catalog.SilentTruthQuest567 && silentTruthScene != nil {
							if frame.ID == 33 && silentScene.owns(questSession, tutorialSession) {
								if !returnNormal("silent_truth_cinematic_2877") {
									return
								}
								continue
							}
							if frame.ID == 31 && !startSilentTruth() {
								return
							}
						}
						if qid == catalog.Story21029Quest && story21029Scene != nil {
							if frame.ID == 33 && storyScene.owns(questSession, tutorialSession) {
								if !returnNormal("early_story_cinematic_21000") {
									return
								}
								continue
							}
							if frame.ID == 31 && !startStory21029() {
								return
							}
						}
						if preludeDone {
							if !returnNormal("ascension_cinematic_400000092") {
								return
							}
							continue
						}
						if latePrelude {
							lastExit = recentDungeonExit{}
							for _, p := range townSession.Placement() {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
							}
							event(map[string]any{"kind": "ascension_return_confirmed", "role": selected.ID})
							continue
						}
						if slotChanged && cn56 {
							items, loadErr := store.Items(context.Background(), selected.ID)
							if loadErr != nil {
								event(map[string]any{"kind": "slot_inventory_error", "error": loadErr.Error()})
								return
							}
							if !refreshActorDetail("equipment_slot_unlocked", items, selected.ID, true) {
								return
							}
						}
					}
					if selected != nil && townSession != nil && frame.ID == 132 && (normalGate || selectorReturnPending) && (tutorialSession == nil || !tutorialSession.Active) {
						packets, err := townSession.ReturnFromSelector(plain)
						if err != nil && (login567 && selected.Mode == characters.CharacterModeOdyssey || training.owns(townSession)) && len(plain) == 0 && !townSession.Transient && townSession.Role.ID == selected.ID && nextDungeon == nil {
							// Odyssey and training are available away from an ordinary entrance.
							// Use only the server's own existing position on cancel.
							packets, err = townSession.Placement(), nil
						}
						if err != nil {
							event(map[string]any{"kind": "selector_return_rejected", "error": err.Error()})
							continue
						}
						for _, p := range packets {
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
						}
						training = trainingGate{}
						normalGate = false
						selectorReturnPending = true
						event(map[string]any{"kind": "selector_return_sent", "role": selected.ID, "position": townSession.Position})
						continue
					}
					if selectorReturnPending && frame.ID == 37 {
						valid := len(plain) == 16
						for _, v := range plain {
							valid = valid && v == 0
						}
						if !valid {
							event(map[string]any{"kind": "selector_return_loading_rejected"})
							continue
						}
						if send(1, 37, []byte{1}) != nil {
							return
						}
						selectorReturnPending = false
						event(map[string]any{"kind": "selector_return_loaded"})
						continue
					}
					if selected != nil && townSession != nil && consumeSelectorReturnFinalizer(&selectorReturnPending, frame.ID, plain) {
						event(map[string]any{"kind": "selector_return_finalized", "role": selected.ID, "response": "none"})
						continue
					}
					if selected != nil && townSession != nil && raid.roster.Request.MichaelaJudgment() && frame.Kind == 1 && (frame.ID == 15 || frame.ID == 16) {
						if send(1, frame.ID, []byte{0, 4, 0}) != nil || send(0, 12, entryNotice(uint16(selected.ID), entryDenied("请先退出审判攻坚队，再选择其他地下城。"))) != nil {
							return
						}
						continue
					}
					if frame.Kind == 1 && (frame.ID == 15 || frame.ID == 16) && len(plain) >= 4 {
						id := binary.LittleEndian.Uint32(plain)
						d, isTraining := trainingRooms[id]
						pending := training.owns(townSession)
						if isTraining || pending && frame.ID == 16 {
							ready := selected != nil && townSession != nil && townSession.Role.ID == selected.ID &&
								!townSession.Transient && (!normalGate || pending) && !selectorReturnPending && !landingPending &&
								nextDungeon == nil && raid.roster.Key == 0 && len(deferredBirth) == 0 &&
								(tutorialSession == nil || !tutorialSession.Active)
							var packets []tutorial.Packet
							var gateErr error
							switch {
							case !ready:
								gateErr = fmt.Errorf("character unavailable for training")
							case frame.ID == 15:
								packets, gateErr = training.open(townSession, d, plain)
								if gateErr == nil {
									normalGate = true
									lastExit = recentDungeonExit{}
								}
							default:
								var scene *tutorial.Session
								scene, packets, gateErr = training.enter(townSession, plain)
								if gateErr == nil {
									scene.Gameplay, scene.RandomOptions = &gameplay, &randomOptions
									scene.Run = fmt.Sprintf("%s-training-%d", base, time.Now().UnixNano())
									tutorialSession, normalGate = scene, false
									event(map[string]any{"kind": "training_room_started", "role": scene.Role, "dungeon": id, "map": scene.Room.ID})
								}
							}
							if gateErr != nil {
								event(map[string]any{"kind": "training_room_rejected", "command": frame.ID, "dungeon": id, "error": gateErr.Error()})
								if send(1, frame.ID, []byte{0, 4, 0}) != nil {
									return
								}
							}
							for _, p := range packets {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
							}
							continue
						}
						if pending && frame.ID == 15 {
							training, normalGate = trainingGate{}, false
						}
					}
					// The quest's [move to dungeon] trigger sends its own C15/C16.
					// Accept the exact solo request, then load the map only once.
					if cn567 && c.Type == 22 && frame.Kind == 1 && (frame.ID == 15 || frame.ID == 16) &&
						len(plain) >= 4 && binary.LittleEndian.Uint32(plain) == ascensionDungeon567 {
						canEnter := selected != nil && townSession != nil && questSession != nil && questSession.World == townSession &&
							!normalGate && !selectorReturnPending && !landingPending && nextDungeon == nil &&
							raid.roster.Key == 0 && len(deferredBirth) == 0 && (tutorialSession == nil || !tutorialSession.Active)
						gated := preludeGate != nil && preludeGate == questSession
						preludeGate = nil
						if !canEnter || frame.ID == 16 && !gated {
							if send(1, frame.ID, []byte{0, 4, 0}) != nil {
								return
							}
							continue
						}
						questSession.InDungeon = false
						scene, err := prepareAscension567(ascensionScene, questSession)
						var packets []tutorial.Packet
						if err == nil {
							packets, err = scene.Handle(frame.ID, plain)
						}
						if err != nil {
							event(map[string]any{"kind": "ascension_entry_rejected", "command": frame.ID, "role": selected.ID, "error": err.Error()})
							if send(1, frame.ID, []byte{0, 4, 0}) != nil {
								return
							}
							continue
						}
						if frame.ID == 15 {
							preludeGate = questSession
						} else {
							tutorialSession = scene
							questSession.InDungeon = true
							lastExit = recentDungeonExit{}
							event(map[string]any{"kind": "ascension_scene_started", "role": selected.ID, "dungeon": scene.Dungeon.ID, "map": scene.Room.ID})
						}
						for _, p := range packets {
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
						}
						continue
					}

					if assaultPlan567 != nil && selected != nil && frame.Kind == 1 && frame.ID == 1539 {
						root, e := gamewire.DecodeAssaultSelection567(plain)
						if !medicineTown() || c.Type != 22 {
							e = fmt.Errorf("assault preview requires ordinary town")
						}
						if humanSocial != nil && humanClient != nil {
							humanSocial.mu.Lock()
							p := humanSocial.sharedPartyLocked(humanClient)
							humanSocial.mu.Unlock()
							if p != nil {
								e = fmt.Errorf("assault preview solo only")
							}
						}
						var choice characters.AssaultChoice567
						if e == nil {
							choice, e = store.ChooseAssault567(context.Background(), selected.ID, assaultPlan567, qc.Source.Checksum, townSession.Position, time.Now(), root, fmt.Sprintf("%s-assault-%d", base, binary.LittleEndian.Uint16(frame.Raw[11:13])))
						}
						if e != nil {
							if send(1, 1539, gamewire.AssaultFailure567()) != nil {
								return
							}
							continue
						}
						if send(0, 1524, gamewire.AssaultStatusBody567(choice.Status)) != nil || send(1, 1539, gamewire.AssaultSelectionBody567(choice.Mission)) != nil {
							return
						}
						continue
					}
					if assaultPlan567 != nil && selected != nil && frame.Kind == 1 && (frame.ID == 15 || frame.ID == 16) && len(plain) >= 4 && assaultPlan567.ContainsID(binary.LittleEndian.Uint32(plain)) {
						event(map[string]any{"kind": "assault_battle_not_enabled", "role": selected.ID, "command": frame.ID})
						if send(1, frame.ID, []byte{0, 4, 0}) != nil {
							return
						}
						continue
					}
					if frame.Kind == 1 && (frame.ID == 15 || frame.ID == 16) && len(plain) >= 4 && training567 != nil {
						if td, ok := training567[binary.LittleEndian.Uint32(plain)]; ok {
							canEnter := selected != nil && townSession != nil && !townSession.Transient && questSession != nil && questSession.World == townSession && uint32(selected.Level) >= td.MinimumLevel && !normalGate && !selectorReturnPending && !landingPending && nextDungeon == nil && raid.roster.Key == 0 && len(deferredBirth) == 0 && (tutorialSession == nil || !tutorialSession.Active)
							var scene *tutorial.Session
							var packets []tutorial.Packet
							var trainErr error
							if !canEnter {
								trainErr = fmt.Errorf("training requires town character")
							} else if frame.ID == 15 {
								trainingRoomGate = nil
								scene, trainErr = tutorial.NewTraining567(td, uint16(selected.ID))
								if trainErr == nil {
									scene.Role = selected.ID
									scene.Store = store
									scene.FatigueUsed = selected.FatigueUsed
									scene.FatigueLimit = selected.Fatigue
									scene.Gameplay = &gameplay
									packets, trainErr = scene.Handle(frame.ID, plain)
								}
								if trainErr == nil {
									trainingRoomGate = scene
								}
							} else {
								scene = trainingRoomGate
								trainingRoomGate = nil
								if scene == nil || scene.Role != selected.ID || scene.Dungeon.ID != td.ID {
									trainErr = fmt.Errorf("training selection has no matching gate")
								} else {
									packets, trainErr = scene.Handle(frame.ID, plain)
								}
								if trainErr == nil {
									tutorialSession = scene
									questSession.InDungeon = true
									lastExit = recentDungeonExit{}
									event(map[string]any{"kind": "training_started", "role": selected.ID, "dungeon": td.ID, "map": scene.Room.ID})
								}
							}
							if trainErr != nil {
								event(map[string]any{"kind": "training_rejected", "command": frame.ID, "error": trainErr.Error()})
								if send(1, frame.ID, []byte{0, 4, 0}) != nil {
									return
								}
								continue
							}
							for _, p := range packets {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
							}
							continue
						}
					}
					if frame.ID == 15 {
						trainingRoomGate = nil
					}
					if selected != nil && townSession != nil && frame.ID == 15 && len(plain) == 8 && (binary.LittleEndian.Uint32(plain) == 0 || arb567 != nil && binary.LittleEndian.Uint32(plain) == catalog.Arbitrator567ID && binary.LittleEndian.Uint32(plain[4:]) == 0 && arbGate567(townSession) || login567 && selected.Mode == characters.CharacterModeOdyssey && odyssey.Rules.IsOdysseyDungeon(binary.LittleEndian.Uint32(plain))) {
						a := wc.Areas[catalog.AreaKey(townSession.Position.Town, townSession.Position.Area)]
						// An odyssey character opens its own level list instead of
						// walking to a source dungeon gate, so the odyssey mode owns
						// this prepare request wherever the client sends it. The
						// ordinary path keeps the source gate requirement.
						odysseyGate := odyssey.Ready && selected.Mode == characters.CharacterModeOdyssey
						if login567 && odysseyGate {
							if tutorialSession != nil && tutorialSession.Active || townSession.Transient {
								if send(1, 15, []byte{0, 4, 0}) != nil {
									return
								}
								continue
							}
							if play.firstGate(townSession) && !arrive567() {
								return
							}
						}
						if a.Kind != "[dungeon gate]" && !odysseyGate {
							event(map[string]any{"kind": "normal_gate_rejected", "reason": "not in source dungeon gate"})
							send(1, 15, []byte{0, 4, 0})
							continue
						}
						// The role may have finished a gate quest since character entry.
						pos := townSession.Position
						if !odysseyGate && pos.Town == 168 && pos.Area >= 5 && pos.Area <= 7 && !refreshSeon(townSession.Role) {
							return
						}
						if !odysseyGate && seaGate567(seaRoutes, townSession) {
							pp, err := seaGatePackets567(seaRoutes, townSession)
							if err != nil {
								event(map[string]any{"kind": "sea_permission_error", "error": err.Error()})
							} else if !sendRaid(pp) {
								return
							}
						}
						normalGate = true
						selectorReturnPending = false
						lastExit = recentDungeonExit{}
						if !primeTransitionAvatar567("before_dungeon_gate") {
							return
						}
						if send(1, 15, []byte{1}) != nil || send(0, 27, make([]byte, 45)) != nil {
							return
						}
						if arb567 != nil && arbGate567(townSession) {
							if p, err := store.ArbitratorProgress567(context.Background(), selected.ID); err == nil {
								if send(0, 2436, tutorial.ArbitratorProgressPacket567(p)) != nil {
									return
								}
							}
						}
						event(map[string]any{"kind": "normal_dungeon_gate_prepared"})
						continue
					}
					if frame.Kind == 1 && frame.ID == 16 && len(plain) >= 4 && binary.LittleEndian.Uint32(plain) == catalog.Arbitrator567ID {
						var scene *tutorial.Session
						var packets []tutorial.Packet
						var err error
						if arb567 == nil || selected == nil || townSession == nil || questSession == nil || tutorialSession != nil && tutorialSession.Active || !normalGate || townSession.Transient || selected.Mode == characters.CharacterModeOdyssey || !arbGate567(townSession) || !tutorial.ArbitratorSelection567(plain) {
							err = fmt.Errorf("arbitrator admission unavailable")
						} else {
							qs, qe := store.Quests(context.Background(), selected.ID, starter.Source.Checksum)
							items, ie := store.Items(context.Background(), selected.ID)
							fame, _ := wornFameForRole567(selected.ID, items, selected.Level)
							if qe != nil || ie != nil || selected.Level < 110 || fame < arb567.Fame || !arbQuest567(qs, townSession.Position.Town) {
								err = fmt.Errorf("arbitrator level, fame or quest admission failed")
							} else {
								scene, err = tutorial.NewQuestDungeon(arb567.Mazes[rand.IntN(4)], uint16(selected.ID))
								if err == nil {
									scene.Arbitrator = arb567
									scene.Store = store
									scene.Role = selected.ID
									scene.Gameplay = &gameplay
									scene.Run = fmt.Sprintf("%s-arbitrator-%d", base, time.Now().UnixNano())
									scene.FatigueUsed, scene.FatigueLimit = selected.FatigueUsed, selected.Fatigue
									packets, err = scene.Handle(16, plain)
								}
							}
						}
						if err != nil {
							event(map[string]any{"kind": "arbitrator_entry_rejected", "error": err.Error()})
							if send(1, 16, []byte{0, 4, 0}) != nil {
								return
							}
							continue
						}
						tutorialSession = scene
						normalGate = false
						selectorReturnPending = false
						lastExit = recentDungeonExit{}
						questSession.InDungeon = true
						selected.FatigueUsed, selected.Fatigue = scene.FatigueUsed, scene.FatigueLimit
						for _, p := range packets {
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
						}
						event(map[string]any{"kind": "arbitrator_entered", "map": scene.Room.ID, "maze": scene.Dungeon.MazeIndex, "fatigue_used": scene.FatigueUsed})
						continue
					}
					// Arad Odyssey: the odyssey client picks a tier from its own
					// level list (aradodyssey.etc [dungeon list by level]) rather
					// than from a story quest, so its selection is answered from the
					// odyssey catalog. Every other character keeps the story path
					// below. Failed tier checks must never fall through to story selection.
					if login567 && selected != nil && questSession != nil && selected.Mode == characters.CharacterModeOdyssey && frame.ID == 16 && len(plain) >= 4 && !odysseyIntro567(tutorialSession, selected, binary.LittleEndian.Uint32(plain)) {
						if townSession == nil || townSession.Transient || tutorialSession != nil && tutorialSession.Active || nextDungeon != nil {
							if send(1, 16, []byte{0, 4, 0}) != nil {
								return
							}
							continue
						}
						session, err := play.scene(selected, questSession, plain, base)
						if err != nil {
							event(map[string]any{"kind": "odyssey_dungeon_rejected", "dungeon": binary.LittleEndian.Uint32(plain), "reason": err.Error()})
							if send(1, 16, []byte{0, 4, 0}) != nil {
								return
							}
							continue
						}
						if !arrive567() {
							return
						}
						session.RandomOptions = &randomOptions
						tutorialSession = session
						normalGate = false
						selectorReturnPending = false
						event(map[string]any{"kind": "odyssey_dungeon_selected", "role": selected.ID, "level": selected.Level, "dungeon": session.Dungeon.ID, "map": session.Room.ID})
					} else if !login567 && selected != nil && questSession != nil && odyssey.Ready && selected.Mode == characters.CharacterModeOdyssey && frame.ID == 16 && len(plain) >= 4 && !odysseyIntro567(tutorialSession, selected, binary.LittleEndian.Uint32(plain)) {
						if tutorialSession != nil && tutorialSession.Active {
							if send(1, 16, []byte{0, 4, 0}) != nil {
								return
							}
							event(map[string]any{"kind": "odyssey_dungeon_rejected", "reason": "already in an active dungeon"})
							continue
						}
						chosen, chooseErr := odyssey.Choose(plain, questSession.Role.Level)
						if chooseErr != nil {
							event(map[string]any{"kind": "odyssey_dungeon_rejected", "dungeon": binary.LittleEndian.Uint32(plain), "reason": chooseErr.Error()})
							send(1, 16, []byte{0, 4, 0})
							continue
						}
						session, err := tutorial.NewQuestDungeon(chosen, uint16(selected.ID))
						if err != nil {
							return
						}
						session.Store = store
						session.Role = selected.ID
						session.Gameplay = &gameplay
						session.RandomOptions = &randomOptions
						// Clearing a tier is what grants the next level, so the source
						// level write hangs off the same clear owner the story dungeons
						// use. Store.AddExperience keeps one authority for the level and
						// its event key makes a replayed clear a no-op.
						tier := chosen.ID
						session.OnClear = func(mapID uint32) error {
							if err := questSession.ClearMap(mapID); err != nil {
								return err
							}
							level, items, err := odyssey.Advance(context.Background(), store, gameplay, selected.ID, tier, questSession.Role.Level)
							if err != nil {
								return err
							}
							if level != questSession.Role.Level {
								questSession.Role.Level = level
								if townSession != nil {
									townSession.Role.Level = level
								}
								event(map[string]any{"kind": "odyssey_level_granted", "role": selected.ID, "dungeon": tier, "level": level})
							}
							for _, item := range items {
								event(map[string]any{"kind": "odyssey_level_reward", "role": selected.ID, "level": level, "item": item})
							}
							return nil
						}
						session.Run = fmt.Sprintf("%s-odyssey-%d", base, time.Now().UnixNano())
						session.Odyssey = true
						session.FatigueLimit = selected.Fatigue
						session.FatigueUsed = selected.FatigueUsed
						tutorialSession = session
						event(map[string]any{"kind": "odyssey_dungeon_selected", "role": selected.ID, "dungeon": chosen.ID, "level": questSession.Role.Level, "map": session.Room.ID})
					} else if selected != nil && questSession != nil && normalGate && frame.ID == 16 && len(plain) >= 4 {
						id := binary.LittleEndian.Uint32(plain)
						if tutorialSession != nil && tutorialSession.Active {
							if send(1, 16, []byte{0, 4, 0}) != nil {
								return
							}
							event(map[string]any{"kind": "quest_dungeon_rejected", "reason": "already in an active dungeon"})
							continue
						}
						qs, err := store.Quests(context.Background(), selected.ID, starter.Source.Checksum)
						if err != nil {
							return
						}
						accepted := map[uint16]bool{}
						for _, q := range qs {
							if q.Status == "accepted" {
								accepted[q.ID] = true
							}
						}
						var chosen catalog.Dungeon
						var chooseErr error
						var needShard bool
						seon := login567 && isSeonNormal(id) && len(plain) == 32 && binary.LittleEndian.Uint32(plain[16:]) == 0
						if id == catalog.PrimevalRoadDungeonID {
							chosen, needShard, chooseErr = selectRoadDungeon(road, store, selected.ID, townSession, plain, qs)
						} else if orderDungeonID(id) {
							chosen, chooseErr = selectOrderDungeon(store, selected.ID, orderDungeons, plain, townSession, questSession.Role.Level)
						} else if login567 && catalog.SeaDungeon567(id) {
							chosen, chooseErr = selectSeaRoute567(store, selected.ID, seaRoutes, plain, townSession, questSession.Role.Level)
						} else if seon {
							chosen, chooseErr = selectSeonNormal(store, selected.ID, questDungeons, plain, townSession, questSession.Role.Level, qs)
						} else {
							chosen, chooseErr = chooseStoryMaze(questDungeons, plain, accepted, questSession.Role.Level)
							if id == catalog.EpilogueDungeon567 && (silentTruthScene == nil || townSession.Position.Town != 252 || townSession.Position.Area != 1 || townSession.Transient) {
								chooseErr = fmt.Errorf("epilogue requires source dungeon gate")
							}

						}
						if chooseErr != nil {
							event(map[string]any{"kind": "quest_dungeon_rejected", "dungeon": id, "reason": chooseErr.Error()})
							if send(1, 16, []byte{0, 4, 0}) != nil || ((seon || catalog.SeaDungeon567(id) || orderDungeonID(id) || id == catalog.PrimevalRoadDungeonID) && send(0, 12, entryNotice(uint16(selected.ID), chooseErr)) != nil) {
								return
							}
							continue
						}
						tutorialSession, err = tutorial.NewQuestDungeon(chosen, uint16(selected.ID))
						if err != nil {
							return
						}
						tutorialSession.Store = store
						tutorialSession.Role = selected.ID
						tutorialSession.Gameplay = &gameplay
						tutorialSession.RandomOptions = &randomOptions
						tutorialSession.OnClear = questSession.ClearMap
						if chosen.ID == catalog.EpilogueDungeon567 && chosen.QuestID == catalog.EpilogueQuest567 {
							tutorialSession.CinematicOnly = true
						}
						tutorialSession.Run = fmt.Sprintf("%s-normal-%d", base, time.Now().UnixNano())
						if chosen.ID == catalog.PrimevalRoadDungeonID {
							if err := tutorialSession.PreparePrimevalRoad(road, selected.Name, needShard); err != nil {
								event(map[string]any{"kind": "primeval_road_prepare_failed", "error": err.Error()})
								tutorialSession = nil
								if send(1, 16, []byte{0, 4, 0}) != nil || send(0, 12, entryNotice(uint16(selected.ID), err)) != nil {
									return
								}
								continue
							}
						} else if chosen.EntryFatigue != 0 {
							tutorialSession.EntryCosts = orderEntryCosts(chosen, itemNames)
							if cn56 && orderDungeonID(chosen.ID) {
								tutorialSession.OrderMail = true
								if err := tutorialSession.PrepareOrder(orderLoot, selected.Name); err != nil {
									event(map[string]any{"kind": "order_prepare_failed", "dungeon": id, "error": err.Error()})
									tutorialSession = nil
									if send(1, 16, []byte{0, 4, 0}) != nil || send(0, 12, entryNotice(uint16(selected.ID), entryDenied("副本奖励数据不完整，未扣除入场材料。"))) != nil {
										return
									}
									continue
								}
							}
						}
						tutorialSession.FatigueLimit = selected.Fatigue
						tutorialSession.FatigueUsed = selected.FatigueUsed
					}
					if login567 && *diregieTag567 && selected != nil && frame.Kind == 1 && frame.ID == 1461 && raid.rule.Raid == 14 {
						seq := binary.LittleEndian.Uint16(frame.Raw[11:13])
						ok := raid.armDiregieLife(tutorialSession, &run) && tutorialSession.HandleRaidTagDeath(seq, plain)
						if ok {
							if send(1, 1461, []byte{1}) != nil {
								return
							}
							raid.armSoloRetreat(tutorialSession, &run, time.Now())
						} else if send(1, 1461, []byte{0, 0x17}) != nil {
							return
						}
						continue
					}
					if login567 && *avatarPresetWire567 && selected != nil && frame.Kind == 1 && (frame.ID == 1585 || frame.ID == 1586 || frame.ID == 1587 || frame.ID == 2096) {
						req, e := gamewire.ParseAvatarPreset567(frame.ID, plain)
						if e != nil || !medicineTown() || raid.roster.Key != 0 {
							if send(1, frame.ID, []byte{0, 19, 0}) != nil {
								return
							}
							continue
						}
						ctx := context.Background()
						prof, pe := starter.Profession(selected.Profession)
						if pe != nil {
							if send(1, frame.ID, []byte{0, 19, 0}) != nil {
								return
							}
							continue
						}
						xp, e := store.TotalExperience(ctx, selected.ID)
						if e != nil {
							if send(1, frame.ID, []byte{0, 19, 0}) != nil {
								return
							}
							continue
						}
						seq := binary.LittleEndian.Uint16(frame.Raw[11:13])
						var frames []entryPacket
						st, e := store.EditAvatarPreset567(ctx, selected.ID, req, fmt.Sprintf("avatar-preset:%s:%d:%d", base, frame.ID, seq), plain, cloneAvatarClassifier, func(it characters.Item) bool { return avatarPresetWearable(*selected, prof.Job, it) }, func(updated []characters.Item) error {
							basic, e := gamewire.UserInfoBasic565WithEquipment(uint16(selected.ID), selected.Name, selected.Profession, selected.PackedGrowth(), selected.Level, validatedMigratedLooks(updated))
							if e != nil {
								return e
							}
							detail, e := equipmentDetailBody(actorDetailEntryBody, selected.ID, updated, currentSkillTrees, xp)
							if e != nil {
								return e
							}
							frames = append(migratedAvatarPackets(updated), entryPacket{"preset_appearance", 0, 2, basic}, entryPacket{"preset_equipment", 0, 2, detail})
							return nil
						})
						if e != nil {
							if send(1, frame.ID, []byte{0, 19, 0}) != nil {
								return
							}
							event(map[string]any{"kind": "avatar_preset_refused", "error": e.Error()})
							continue
						}
						for _, p := range frames {
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
						}
						if send(1, frame.ID, gamewire.AvatarPresetResult567(req)) != nil {
							return
						}
						if body, e := avatarPresetSnapshot(store, selected.ID, st, nil); e == nil {
							if send(0, 1585, body) != nil {
								return
							}
						}
						continue
					}
					if login567 && *npcFavorWire567 && selected != nil && frame.Kind == 1 && frame.ID == 806 {
						req, e := gamewire.ParseNPCFavor567(plain)
						if e != nil || !medicineTown() {
							if send(1, 806, gamewire.NPCFavorRefusal567()) != nil {
								return
							}
							continue
						}
						seq := binary.LittleEndian.Uint16(frame.Raw[11:13])
						result, e := store.ApplyNPCFavor567(context.Background(), selected.ID, npcFavorRules, req, fmt.Sprintf("npcfavor806:%s:%d", base, seq), plain, time.Now(), itemByTemplate)
						if e != nil {
							if send(1, 806, gamewire.NPCFavorRefusal567()) != nil {
								return
							}
							event(map[string]any{"kind": "npc_favor_refused", "error": e.Error()})
							continue
						}
						if req.Operation == 0 {
							rows, _, e := store.SharedMaterialRows(context.Background(), selected.ID)
							if e != nil {
								return
							}
							body, e := gamewire.SharedMaterialSnapshot(rows)
							if e != nil || send(0, 13, body) != nil {
								return
							}
						} else if req.Operation == 2 {
							items, e := store.Items(context.Background(), selected.ID)
							if e != nil {
								return
							}
							row := gamewire.EmptyItemRecord(req.Slot)
							for _, it := range items {
								if it.Space == 0 && it.Slot == req.Slot {
									row = gamewire.StoredItemRecord(it)
									break
								}
							}
							if send(0, 14, gamewire.SpaceItemUpdate(0, []gamewire.SpaceRow{{Record: row}})) != nil {
								return
							}
						}
						if send(1, 806, gamewire.NPCFavorReply567(req, result)) != nil {
							return
						}
						continue
					}
					if login567 && *moodWire567 && selected != nil && frame.Kind == 1 && frame.ID == 254 {
						m, e := gamewire.ParseMoodSelect567(plain)
						code := byte(1)
						if e == nil && medicineTown() {
							_, e = store.Mood567(context.Background(), selected.ID, moodRules, &m)
							if e == nil {
								code = 0
							} else {
								code = 3
							}
						}
						if send(1, 254, gamewire.MoodSelectReply567(m, code)) != nil {
							return
						}
						if code == 0 {
							items, e := store.Items(context.Background(), selected.ID)
							if e != nil {
								return
							}
							basic, e := gamewire.UserInfoBasic565WithEquipment(uint16(selected.ID), selected.Name, selected.Profession, selected.PackedGrowth(), selected.Level, validatedMigratedLooks(items))
							if e != nil || send(0, 2, basic) != nil {
								return
							}
						}
						continue
					}
					if login567 && *renameWire567 && logged && frame.Kind == 1 && frame.ID == 135 {
						idx, branch, req, e := gamewire.ParseRename567(plain)
						allowed := e == nil && branch == 5 && selected != nil && medicineTown() && int(idx) < len(renameRoster) && renameRoster[idx] == selected.ID
						if allowed && humanSocial != nil && humanClient != nil {
							ids, _ := humanSocial.members(humanClient)
							allowed = len(ids) < 2
						}
						if !allowed {
							if send(1, 135, gamewire.RenameReply567(2)) != nil {
								return
							}
							continue
						}
						prof, e := starter.Profession(selected.Profession)
						if e != nil {
							if send(1, 135, gamewire.RenameReply567(2)) != nil {
								return
							}
							continue
						}
						now := time.Now()
						seq := binary.LittleEndian.Uint16(frame.Raw[11:13])
						key := fmt.Sprintf("rename135:%s:%d", base, seq)
						result, e := store.RenameCharacter567(context.Background(), selected.ID, req, key, plain, now, func(item uint32, level byte, quantity uint32, state []byte) error {
							return upgradeTickets.CheckRenameTicket567(item, int(level), prof.Job, quantity, state, now)
						})
						if e != nil {
							code := uint16(2)
							if result.CooldownUntil > 0 {
								code = 3
								if notice, e := gamewire.RenameCooldownNotice567(result.CooldownUntil); e == nil && send(0, 488, notice) != nil {
									return
								}
							}
							if send(1, 135, gamewire.RenameReply567(code)) != nil {
								return
							}
							continue
						}
						selected.Name = result.Name
						townSession.Role.Name = result.Name
						items, e := store.Items(context.Background(), selected.ID)
						if e != nil {
							return
						}
						row := gamewire.EmptyItemRecord(req.Slot)
						for _, it := range items {
							if it.Space == 0 && it.Slot == req.Slot {
								row = gamewire.StoredItemRecord(it)
								break
							}
						}
						if send(0, 14, gamewire.SpaceItemUpdate(0, []gamewire.SpaceRow{{Record: row}})) != nil {
							return
						}
						basic, e := gamewire.UserInfoBasic565WithEquipment(uint16(selected.ID), selected.Name, selected.Profession, selected.PackedGrowth(), selected.Level, validatedMigratedLooks(items))
						if e != nil || send(0, 2, basic) != nil {
							return
						}
						if send(1, 135, gamewire.RenameReply567(0)) != nil {
							return
						}
						continue
					}
					if login567 && *titleBookWire567 && selected != nil && frame.Kind == 1 && (frame.ID == 404 || frame.ID == 405) {
						if !medicineTown() {
							continue
						}
						req, e := gamewire.ParseTitleBookMove567(frame.ID, plain)
						if e != nil {
							continue
						}
						item, e := store.MoveTitleBook567(context.Background(), selected.ID, req, titleBookRules, itemByTemplate)
						if e != nil {
							event(map[string]any{"kind": "title_book_move_refused", "error": e.Error()})
							continue
						}
						if !req.Into {
							req.Slot = item.Slot
						}
						if send(1, frame.ID, gamewire.TitleBookReply567(req)) != nil {
							return
						}
						row := gamewire.EmptyItemRecord(req.Slot)
						if !req.Into {
							row = gamewire.StoredItemRecord(item)
						}
						if send(0, 14, gamewire.SpaceItemUpdate(req.Space, []gamewire.SpaceRow{{Record: row}})) != nil {
							return
						}
						items, e := store.TitleBookItems567(context.Background(), selected.ID, titleBookRules)
						if e != nil {
							return
						}
						body, e := gamewire.TitleBookSync567(byte(req.BookSlot/catalog.TitleBookStride567), items)
						if e != nil || send(0, 344, body) != nil {
							return
						}
						if req.Space == 3 {
							latest, e := store.Items(context.Background(), selected.ID)
							if e != nil || !refreshActorDetail("title_book_move", latest, selected.ID, true) || !refreshWorn("title_book_move", nil) {
								return
							}
						}
						continue
					}
					if login567 && *titleAchievementWire567 && selected != nil && frame.Kind == 1 && frame.ID == 409 {
						seq := binary.LittleEndian.Uint16(frame.Raw[11:13])
						body, e := titleProgress.progress(store, selected.ID, titleAchievementRules, seq, plain, buffLookup)
						if e == nil {
							if send(1, 409, body) != nil {
								return
							}
						} else {
							q, delta, _ := gamewire.ParseTitleAchievement567(plain)
							event(map[string]any{"kind": "title_achievement_progress_refused", "role": selected.ID, "quest": q, "delta": delta, "error": e.Error()})
						}
						continue
					}
					if login567 && *aiCompanionWire567 && selected != nil && frame.Kind == 1 && frame.ID == 1719 {
						if medicineTown() {
							slots, e := gamewire.DecodeAISelection567(plain)
							if e == nil {
								roles, e := store.AICompanionSelection567(context.Background(), selected.ID, slots)
								if e == nil {
									if send(0, 1754, gamewire.AISelection567(roles)) != nil || send(1, 1719, gamewire.AIReply567()) != nil {
										return
									}
									continue
								}
							}
						}
						continue
					}
					if login567 && *aiCompanionWire567 && selected != nil && frame.Kind == 1 && frame.ID == 1811 && gamewire.AITagRequest567(plain) {
						body, e := aiCompanion.snapshot(store, *selected, tutorialSession, starter, hotbar)
						if e == nil {
							if send(0, 1382, body) != nil || send(0, 1879, gamewire.AITagDone567()) != nil {
								return
							}
						} else {
							event(map[string]any{"kind": "ai_companion_snapshot_refused", "error": e.Error()})
						}
						if send(1, 1811, gamewire.AIReply567()) != nil {
							return
						}
						continue
					}
					if selected != nil && frame.Kind == 1 && (frame.ID == 40 || frame.ID == 41) {
						seq := binary.LittleEndian.Uint16(frame.Raw[11:13])
						var packets []tutorial.Packet
						var lifeErr error
						wasDead := tutorialSession.PlayerDead()
						lifeNow := time.Now()
						if tutorialSession == nil || tutorialSession.Role != selected.ID {
							lifeErr = fmt.Errorf("life request outside selected dungeon")
						} else {
							if login567 {
								raid.armDiregieLife(tutorialSession, &run)
							}
							packets, lifeErr = tutorialSession.HandleLifeAt(frame.ID, seq, plain, lifeNow)
							if lifeErr == nil && frame.ID == 41 && wasDead && !tutorialSession.PlayerDead() && raid.armDiregieLife(tutorialSession, &run) {
								run.nextAt = time.Time{}
							}
						}
						if lifeErr != nil {
							event(map[string]any{"kind": "character_life_rejected", "role": selected.ID, "command": frame.ID, "error": lifeErr.Error()})
							if frame.ID == 41 && send(1, 41, gamewire.ReviveFailure()) != nil {
								return
							}
							continue
						}
						if !sendLife(packets, "client", seq) {
							return
						}
						if frame.ID == 41 && wasDead && tutorialSession != nil && !tutorialSession.PlayerDead() && conquest.scene == tutorialSession && course != nil && course.worldBoss != nil {
							client := conquestClient{course: course, role: selected, town: townSession, key: conquest.key, connection: base}
							state, e := conquest.worldBossRevived(lifeNow, client)
							if e != nil {
								event(map[string]any{"kind": "worldboss_revive_deadline_error", "role": selected.ID, "error": e.Error()})
								return
							}
							if !sendRaid(state) {
								return
							}
						}
						if frame.ID == 41 && conquest.scene == tutorialSession && conquest.dream != nil && conquest.dream.Coins < conquest.coinsBefore+uint32(tutorialSession.RaidCoinsUsed()) {
							client := conquestClient{course: course, role: selected, town: townSession, key: conquest.key}
							if err := conquest.dreamUpdate(time.Now(), client, "coin", 0, 0, 0, conquest.coinsBefore+uint32(tutorialSession.RaidCoinsUsed())); err == nil {
								if !sendRaid(conquest.dreamBoard(time.Now())) {
									return
								}
							}
						}
						if frame.ID == 40 && !wasDead && tutorialSession.PlayerDead() && conquest.scene == tutorialSession && conquest.phase == conquestPlaying && conquest.view.Content == 32 {
							conquest.view.DiePenalty += conquest.course.rule.ActionPointDiePenalty
							state, err := conquest.board(time.Now())
							if err != nil || !sendRaid(state) {
								return
							}
						}
						if frame.ID == 40 && len(packets) > 0 && legion.armDefeat(tutorialSession) {
							event(map[string]any{"kind": "legion_defeat_pending", "role": selected.ID, "content": legion.content, "phase": legion.view.Phase, "deadline": legion.readyAt})
						}
						if len(packets) > 0 && raid.battle != nil && (frame.ID == 40 || frame.ID == 41) && raid.judgmentLife(time.Now(), &run, tutorialSession) {
							if !sendRaid([]gamewire.RaidPacket{soloNotice(uint16(selected.ID), "可使用复活币或撤退。30 秒后如未复活，将自动撤回营地并保留审判进度。")}) {
								return
							}
						}
						if frame.ID == 40 && len(packets) > 0 && raid.armSoloRetreat(tutorialSession, &run, time.Now()) {
							if !sendRaid([]gamewire.RaidPacket{soloNotice(uint16(selected.ID), fmt.Sprintf("如未复活，%d 秒后自动撤退，可在营地重试本关。", int(tutorial.SoloDeathTimeout/time.Second)))}) {
								return
							}
						}
						if frame.ID == 40 && len(packets) > 0 && !soloDeathDeadline(tutorialSession, townSession, selected).IsZero() {
							msg := fmt.Sprintf("倒地后如未复活，将在 %d 秒后自动返回城镇。", int(tutorial.SoloDeathTimeout/time.Second))
							if notice, e := gamewire.SystemNotice(uint16(selected.ID), msg); e == nil && send(0, 12, notice) != nil {
								return
							}
						}
						continue
					}
					if selected != nil && townSession != nil && frame.Kind == 1 && frame.ID == 42 && len(plain) == 0 {
						if tutorialSession == nil || !tutorialSession.Active {
							if !normalGate && nextDungeon == nil {
								for _, p := range lastExit.retry(time.Now(), townSession) {
									if send(p.Kind, p.ID, p.Body) != nil {
										return
									}
								}
							}
							continue
						}
						if tutorialSession.Dungeon.ID == 100005122 {
							if !sendRaid(michaelaTownPackets(*selected, townSession.Position, true)) {
								return
							}
							tutorialSession = nil
							normalGate = false
							dungeonWornRefreshPending = false
							event(map[string]any{"kind": "michaela_return_to_town", "role": selected.ID})
							continue
						}
						if !tutorialSession.Normal {
							// CMD42 is the client's first-tutorial completion return.
							// Scripted profession intros may never set Completed on the
							// server; persisting only the combat-marker case sent those
							// roles to town without saving completion, so every later
							// selection restarted the tutorial.
							combatMarker := tutorialSession.Completed
							result, err := finishTutorialReturn(context.Background(), store, starter.Source.Checksum, tutorialSession, login567)
							if err != nil {
								event(map[string]any{"kind": "tutorial_finish_error", "error": err.Error()})
								continue
							}
							townSession.Position = result.Position
							selected.Level = result.Level
							townSession.Role.Level = result.Level
							questSession.Role.Level = result.Level
							landingPending = true
							normalGate = false
							if send(1, 42, []byte{1}) != nil {
								return
							}
							state := binary.LittleEndian.AppendUint16([]byte{1}, uint16(selected.ID))
							state = append(state, 0)
							if send(0, 3, state) != nil {
								return
							}
							event(map[string]any{"kind": "tutorial_completion_committed", "landing": result.Position, "combat_marker": combatMarker,
								"role": selected.ID, "level": result.Level, "total": result.Total, "granted": result.Granted})
							if result.Granted > 0 {
								xpBody, err := tutorialExperiencePacket(context.Background(), tutorialSession, result)
								if err != nil {
									event(map[string]any{"kind": "tutorial_experience_packet_error", "role": selected.ID, "error": err.Error()})
									return
								}
								if send(0, 37, xpBody) != nil {
									return
								}
							}
							continue
						}
						if cn567 && c.Type == 22 {
							preludeExit.record(tutorialSession, questSession, time.Now())
						}
						if !returnNormal("request") {
							return
						}
						continue
					}
					if selected != nil && frame.Kind == 1 && frame.ID == awakeningCommand {
						var update awakeningUpdate
						var err error
						message := "请回到城镇并等待角色加载完成后再觉醒。"
						if questSession == nil || questSession.Role.ID != selected.ID || townSession == nil || normalGate || selectorReturnPending || landingPending || nextDungeon != nil || len(deferredBirth) > 0 || tutorialSession != nil && tutorialSession.Active {
							err = fmt.Errorf("awakening requires an active town character")
						} else {
							update, err = awakenInTown(store, *selected, starter, &qc, gameplay, hotbar, actorDetailEntryBody, plain)
							if err != nil {
								message = characters.AwakeningNotice(err)
							}
						}
						if err != nil {
							event(map[string]any{"kind": "awakening_rejected", "role": selected.ID, "error": err.Error()})
							if send(1, awakeningCommand, characters.Refusal()) != nil {
								return
							}
							if notice, e := gamewire.SystemNotice(uint16(selected.ID), message); e == nil && send(0, 12, notice) != nil {
								return
							}
							continue
						}
						prev := selected.Awakening
						selected.Awakening, selected.Level = update.role.Awakening, update.role.Level
						questSession.Role.Awakening, questSession.Role.Level = selected.Awakening, selected.Level
						townSession.Role.Awakening, townSession.Role.Level = selected.Awakening, selected.Level
						currentSkillTrees = update.trees
						actorDetailEntryBody = update.baseline
						event(map[string]any{"kind": "awakening_saved", "role": selected.ID, "previous": prev, "stage": selected.Awakening, "level": selected.Level, "skills": [2]int{len(currentSkillTrees[0]), len(currentSkillTrees[1])}})
						for _, packet := range update.packets {
							if send(packet.Kind, packet.ID, packet.Body) != nil {
								return
							}
						}
						actorDetailRefreshed = true
						continue
					}
					if selected != nil && frame.Kind == 1 && (frame.ID == 29 || frame.ID == 28 || cn56 && (frame.ID == 483 || frame.ID == 2179)) {
						seq := binary.LittleEndian.Uint16(frame.Raw[11:13])
						if lastSkill.match(frame.ID, seq, plain) {
							if send(1, frame.ID, lastSkill.ack) != nil {
								return
							}
							continue
						}
					}
					if selected != nil && frame.Kind == 1 && (frame.ID == 29 || cn56 && frame.ID == 483) {
						var err error
						var next [2][]gamewire.Skill
						var packets []entryPacket
						action := "skill_purchase"
						if frame.ID == 483 {
							action = "skill_reset"
						}
						if len(deferredBirth) > 0 || tutorialSession != nil && tutorialSession.Active || frame.ID == 483 && (townSession == nil || selectorReturnPending || landingPending || nextDungeon != nil) {
							err = fmt.Errorf("learning requires a loaded town actor")
						} else {
							next, packets, err = skillPagePlan(frame.ID, store, *selected, starter, gameplay, hotbar, currentSkillTrees, plain, actorDetailEntryBody)
						}
						if err != nil {
							event(map[string]any{"kind": action + "_rejected", "role": selected.ID, "command": frame.ID, "error": err.Error()})
							if send(1, frame.ID, characters.Refusal()) != nil {
								return
							}
							if cn56 {
								msg := "技能操作未保存，请在城镇内重新打开技能栏后再试。"
								if strings.Contains(err.Error(), "insufficient source SP") {
									msg = "技能点不足，请检查两页技能已使用的 SP。"
								}
								if notice, e := gamewire.SystemNotice(uint16(selected.ID), msg); e == nil && send(0, 12, notice) != nil {
									return
								}
							}
							continue
						}
						currentSkillTrees = next
						lastSkill.remember(frame.ID, binary.LittleEndian.Uint16(frame.Raw[11:13]), plain, packets[0].Body)
						for _, p := range packets {
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
							os.WriteFile(filepath.Join(*out, base+"-"+p.Name+".bin"), p.Body, 0600)
						}
						if cn56 && !sendCombos(*selected, currentSkillTrees) {
							return
						}
						event(map[string]any{"kind": action + "_saved", "role": selected.ID, "command": frame.ID, "page": plain[0], "request_hex": fmt.Sprintf("%x", plain)})
						continue
					}
					if login567 && adventureQueryEnabled567 && oathClaims != nil && selected != nil && frame.Kind == 1 && (frame.ID == 2405 || frame.ID == 2416) {
						// Real season rewards are per account; the selected
						// character owns the delivered item. Never grant during a
						// transition or dungeon, or fabricate an item on failure.
						ctx := context.Background()
						value, claimErr := gamewire.DecodeOathClaim567(frame.ID, plain)
						if claimErr == nil && !medicineTown() {
							claimErr = fmt.Errorf("season rewards require a loaded town actor")
						}
						var state characters.OathProgress567
						var granted []characters.Item
						if claimErr == nil {
							op := fmt.Sprintf("%s:%d:%d", base, frame.ID, binary.LittleEndian.Uint16(frame.Raw[11:13]))
							state, granted, claimErr = store.ClaimOathSeason567(ctx, selected.ID, frame.ID, value, op, *oathClaims, time.Now())
						}
						if claimErr != nil {
							event(map[string]any{"kind": "oath_season_claim_rejected", "role": selected.ID, "command": frame.ID, "value": value, "error": claimErr.Error()})
							continue
						}
						items, itemErr := store.Items(ctx, selected.ID)
						gold, goldErr := store.Gold(ctx, selected.ID)
						if itemErr != nil || goldErr != nil {
							event(map[string]any{"kind": "oath_season_claim_sync_error", "role": selected.ID, "items_error": fmt.Sprint(itemErr), "gold_error": fmt.Sprint(goldErr)})
							return
						}
						if send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
							return
						}
						for _, pkt := range gamewire.OathProgressEntry567(oathClaims.Season, selected.Level, state) {
							if send(pkt.Kind, pkt.ID, pkt.Body) != nil {
								return
							}
						}
						if send(1, frame.ID, []byte{1}) != nil {
							return
						}
						event(map[string]any{"kind": "oath_season_claimed", "role": selected.ID, "command": frame.ID, "value": value, "grants": len(granted), "claimed": state.Claimed, "acquisitions": state.Acquisitions})
						continue
					}
					if *explorerPurchasePreview567 && login567 && adventureQueryEnabled567 && explorerWalletRules != nil && upgradeTickets != nil && selected != nil && frame.Kind == 1 && frame.ID == 1406 {
						ctx := context.Background()
						shop, item, count, purchaseErr := gamewire.DecodeExplorerPurchase567(plain)
						if purchaseErr == nil && !medicineTown() {
							purchaseErr = fmt.Errorf("explorer purchases require a loaded town actor")
						}
						req := gamewire.AdventureInfoRequest{RoleID: selected.ID, Version: "567"}
						if purchaseErr == nil {
							overview, overviewErr := store.ExplorerOverview567(ctx, selected.ID, explorerWalletRules)
							purchaseErr = overviewErr
							if purchaseErr == nil {
								_, purchaseErr = gamewire.AdventureOverview567(req, byte(c.ServerID), uint32(c.ChannelID), overview)
							}
						}
						if purchaseErr == nil {
							key := fmt.Sprintf("%s:1406:%d", base, binary.LittleEndian.Uint16(frame.Raw[11:13]))
							_, purchaseErr = store.BuyExplorerWallet(ctx, selected.ID, shop, item, count, key, explorerWalletRules, upgradeTickets.StackableDef, time.Now(), true)
						}
						if purchaseErr != nil {
							event(map[string]any{"kind": "explorer_purchase_rejected", "role": selected.ID, "error": purchaseErr.Error()})
							if send(1, 1406, []byte{0, 3, 0}) != nil {
								return
							}
							continue
						}
						items, itemsErr := store.Items(ctx, selected.ID)
						gold, goldErr := store.Gold(ctx, selected.ID)
						overview, overviewErr := store.ExplorerOverview567(ctx, selected.ID, explorerWalletRules)
						if itemsErr != nil || goldErr != nil || overviewErr != nil {
							event(map[string]any{"kind": "explorer_purchase_refresh_error", "role": selected.ID, "items_error": fmt.Sprint(itemsErr), "gold_error": fmt.Sprint(goldErr), "overview_error": fmt.Sprint(overviewErr)})
							return
						}
						body, wireErr := gamewire.AdventureOverview567(req, byte(c.ServerID), uint32(c.ChannelID), overview)
						if wireErr != nil {
							event(map[string]any{"kind": "explorer_purchase_refresh_error", "role": selected.ID, "error": wireErr.Error()})
							return
						}
						if send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil ||
							send(0, 1331, body[1:]) != nil || send(1, 1406, []byte{1}) != nil {
							return
						}
						continue
					}
					if *explorerRosterPreview567 && login567 && adventureQueryEnabled567 && selected != nil && frame.Kind == 1 && (frame.ID == 1468 || frame.ID == 1469 || frame.ID == 1470) {
						key := fmt.Sprintf("%s:%d:%d", base, frame.ID, binary.LittleEndian.Uint16(frame.Raw[11:13]))
						reply, rosterErr := explorerRosterAction567(store, selected.ID, frame.ID, byte(c.ServerID), plain, key, medicineTown())
						if rosterErr != nil {
							event(map[string]any{"kind": "explorer_roster_rejected", "role": selected.ID, "command": frame.ID, "error": rosterErr.Error()})
							reply = []byte{0, 3, 0}
						}
						if send(1, frame.ID, reply) != nil {
							return
						}
						continue
					}
					if login567 && adventureQueryEnabled567 && explorerWalletRules != nil && selected != nil && frame.Kind == 1 && frame.ID == 1395 {
						req, advErr := gamewire.DecodeAdventureInfo567(plain)
						if advErr != nil || req.RoleID != selected.ID {
							event(map[string]any{"kind": "adventure_info_567_rejected", "role": selected.ID, "error": fmt.Sprint(advErr)})
							continue
						}
						ctx := context.Background()
						var body []byte
						if req.Mode == 2 {
							roster, e := store.ExplorerRoster(ctx, selected.ID, nil)
							advErr = e
							if advErr == nil {
								body, advErr = gamewire.AdventureRoster567(req, byte(c.ServerID), uint32(c.ChannelID), roster)
							}
						} else {
							overview, e := store.ExplorerOverview567(ctx, selected.ID, explorerWalletRules)
							advErr = e
							if advErr == nil {
								body, advErr = gamewire.AdventureOverview567(req, byte(c.ServerID), uint32(c.ChannelID), overview)
							}
						}
						if advErr != nil {
							event(map[string]any{"kind": "adventure_info_567_error", "role": selected.ID, "mode": req.Mode, "error": advErr.Error()})
							continue
						}
						if send(1, 1395, body) != nil {
							return
						}
						event(map[string]any{"kind": "adventure_info_567_sent", "role": selected.ID, "mode": req.Mode, "plain_bytes": len(body)})
						continue
					}
					if selected != nil && frame.ID == 1395 {
						advReq, advErr := gamewire.DecodeAdventureInfoRequest(plain)
						if advErr != nil || advReq.RoleID != selected.ID {
							event(map[string]any{"kind": "adventure_info_rejected", "request_hex": fmt.Sprintf("%x", plain), "error": fmt.Sprint(advErr)})
							continue
						}
						if login567 || advReq.Version == "565" {
							// 565 request uses u32 role id + 12 zero bytes. The old
							// 5534-byte roster reply is not accepted by the 565
							// client, so do not answer with it; wait for the real
							// 565 response layout (see 阻塞.md BLK-03).
							event(map[string]any{"kind": "adventure_info_565_deferred", "role": selected.ID, "request_hex": fmt.Sprintf("%x", plain)})
							continue
						}
						roles, err := store.List(context.Background())
						if err != nil {
							event(map[string]any{"kind": "adventure_info_error", "error": err.Error()})
							continue
						}
						body, err := gamewire.AdventureInfo(uint16(selected.ID), roles)
						if err != nil {
							event(map[string]any{"kind": "adventure_info_error", "error": err.Error()})
							continue
						}
						// 先补发登记状态再回应答:客户端在这个应答的处理里就会重建
						// 图鉴格位,通知必须已经在本地管理器里。
						if !adventureNotify("before_adventure_info") {
							return
						}
						if send(1, 1395, body) != nil {
							return
						}
						event(map[string]any{"kind": "adventure_info_sent", "role": selected.ID, "plain_bytes": len(body)})
						continue
					}
					if selected != nil && frame.ID == 2139 && login567 {
						req, err := gamewire.DecodeAdventureBook567(plain)
						var template uint32
						if err == nil && (adventureBooks567 == nil || townSession == nil || len(deferredBirth) > 0 || tutorialSession != nil && tutorialSession.Active) {
							err = fmt.Errorf("adventure book requires loaded town")
						}
						if err == nil && len(frame.Raw) >= 13 {
							key := fmt.Sprintf("%s:%d", base, binary.LittleEndian.Uint16(frame.Raw[11:13]))
							template, err = store.RegisterAdventureBook567(context.Background(), selected.ID, req.Book, uint16(req.Slot), key, starter.Source.Checksum, adventureBooks567, catalogItem)
						} else if err == nil {
							err = fmt.Errorf("missing book frame identity")
						}
						if err != nil {
							event(map[string]any{"kind": "adventure_book_567_rejected", "error": err.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							if send(1, 2139, gamewire.AdventureBookReply567(false, req, 0)) != nil {
								return
							}
							continue
						}
						items, err := store.Items(context.Background(), selected.ID)
						if err != nil {
							return
						}
						gold, err := store.Gold(context.Background(), selected.ID)
						if err != nil {
							return
						}
						if send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil || !adventureNotify("book_registration_567") || send(1, 2139, gamewire.AdventureBookReply567(true, req, template)) != nil {
							return
						}
						event(map[string]any{"kind": "adventure_book_567_registered", "role": selected.ID, "book": req.Book, "slot": req.Slot, "template": template})
						if questSession != nil {
							if _, err := questSession.SettleAdventureCollection(); err == nil {
								if qp, err := questSession.Refresh(); err == nil {
									for _, p := range qp {
										if send(p.Kind, p.ID, p.Body) != nil {
											return
										}
									}
								}
							}
						}
						continue
					}
					if selected != nil && frame.ID == 2139 {
						// 冒险图鉴"添加装备"。此前服务端对 CMD2139 完全不应答,
						// 客户端 1440c6360 收不到任何东西,按钮就"没反应"。
						request, err := characters.DecodeAdventureRegistration(plain)
						if err == nil && (len(deferredBirth) > 0 || tutorialSession != nil && tutorialSession.Active) {
							err = fmt.Errorf("adventure collection registration requires a loaded town actor")
						}
						// v67/v70 两次实测该字段都是 1,且登记对象都取自背包;
						// 出现其它值说明是本版本尚未取证的空间,拒绝而不是猜。
						if err == nil && (request.Space != 1 || request.Kind != 0) {
							err = fmt.Errorf("unverified adventure collection space %d/%d", request.Space, request.Kind)
						}
						var template uint32
						if err == nil {
							template, err = store.RegisterAdventureCollectionItem(context.Background(), selected.ID, starter.Source.Checksum, request)
						}
						var items []characters.Item
						var gold uint32
						if err == nil {
							items, err = store.Items(context.Background(), selected.ID)
						}
						if err == nil {
							gold, err = store.Gold(context.Background(), selected.ID)
						}
						if err != nil {
							event(map[string]any{"kind": "adventure_registration_rejected", "error": err.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							if send(1, 2139, characters.Refusal()) != nil {
								return
							}
							continue
						}
						// 2026-09-16 v78:登记成功即按确认框原文消耗装备(RegisterAdventureCollection
						// Item 在同一事务里删除该格并写登记表),图鉴点亮由服务端主动发的
						// NOTI1331 + NOTI2425 完成。两条通知必须**先于**应答发出:客户端在
						// 应答(0x1440C6360)里就整窗重建格位,通知晚到会让"(0/1)"计数
						// 定格在重建时的旧值、任务条件也判定不通过。
						if !adventureNotify("before_registration_ack") {
							return
						}
						if send(1, 2139, gamewire.AdventureCollectionRegistered()) != nil ||
							send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
							return
						}
						event(map[string]any{"kind": "adventure_registration_saved", "role": selected.ID, "slot": request.Slot, "template": template})
						if questSession != nil {
							// 登记已由服务端确认:把"登记装备"类任务的条件记账推进
							// (remaining=0)。客户端不能本地判定图鉴条件,只有服务端
							// 把进度记上,任务面板才会允许交任务(否则死锁)。
							if changed, advErr := questSession.SettleAdventureCollection(); advErr != nil {
								event(map[string]any{"kind": "adventure_registration_quest_progress_error", "error": advErr.Error()})
							} else if changed {
								event(map[string]any{"kind": "adventure_registration_quest_progressed", "role": selected.ID, "template": template})
							}
							qp, questErr := questSession.Refresh()
							if questErr != nil {
								event(map[string]any{"kind": "adventure_registration_quest_refresh_error", "error": questErr.Error()})
								continue
							}
							for _, p := range qp {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
							}
						}
						continue
					}
					if selected != nil && skyRules567 != nil && frame.Kind == 1 && (frame.ID == 2425 || frame.ID == 2426 || frame.ID == 2427) {
						ctx := context.Background()
						route, count, e := gamewire.DecodeSky567(frame.ID, plain)
						var out characters.SkyResult567
						if e == nil {
							items, er := store.Items(ctx, selected.ID)
							if er != nil {
								e = er
							} else {
								fame, _ := wornFameForRole567(selected.ID, items, selected.Level)
								out, e = store.SkyAction567(ctx, selected.ID, skyRules567, frame.ID, route, count, fmt.Sprintf("%s-sky-%d", base, binary.LittleEndian.Uint16(frame.Raw[11:13])), time.Now(), fame, medicineTown(), true)
							}
						}
						if e != nil {
							event(map[string]any{"kind": "sky_rejected", "error": e.Error()})
							if send(1, frame.ID, gamewire.SkyFailure567(3)) != nil {
								return
							}
							continue
						}
						skyCurrent := out.State
						if out.Replay {
							if current, er := store.SkyState567(ctx, selected.ID, skyRules567, time.Now()); er == nil {
								skyCurrent = current
							}
						}
						if send(0, 2870, gamewire.SkyInfo567(skyCurrent)) != nil || send(1, frame.ID, gamewire.SkySuccess567(frame.ID, out)) != nil {
							return
						}
						items, e := store.Items(ctx, selected.ID)
						gold, er := store.Gold(ctx, selected.ID)
						if e != nil || er != nil || send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
							return
						}
						cap, rows, e := store.Vault(ctx, selected.ID)
						if e == nil {
							list := make([]gamewire.ItemRecord, 0, len(rows))
							for _, v := range rows {
								list = append(list, gamewire.InventoryStateRecord(v))
							}
							if send(0, 13, gamewire.PersonalVault(cap, list)) != nil {
								return
							}
						}
						if out.Mailed && !sendCNAlarm() {
							return
						}
						accountVaultSentRole = 0
						knightShieldSentRole = 0
						skySentRole = 0
						materialRole = 0
						eventInvRole = 0
						continue
					}
					if selected != nil && frame.ID == 21 && frame.Kind == 1 {
						if eventExchangeRules != nil && eventExchangeRequest567(plain) {
							req, _ := characters.DecodeEventExchangeBuy567(plain)
							if !eventExchangeBuy567(store, *selected, eventExchangeRules, plain, fmt.Sprintf("%s-event-exchange-%d", base, binary.LittleEndian.Uint16(frame.Raw[11:13])), medicineTown() && eventExchangeLocation567(townSession, req.Shop, road, destiny3Enabled, int(c.Type)), time.Now(), send, event) {
								return
							}
							continue
						}
						if login567 && isOdysseyShop567(plain) {
							if !odysseyPurchases.buy(store, *selected, odysseyShop, plain, binary.LittleEndian.Uint16(frame.Raw[11:13]), medicineTown(), send, event) {
								return
							}
							continue
						}
						if cn567 && isChampionshipShop567(plain) {
							if !championshipShop.buy(store, *selected, upgradeTickets, plain, binary.LittleEndian.Uint16(frame.Raw[11:13]), medicineTown(), time.Now(), send, event) {
								return
							}
							continue
						}
						// 商店购买(NPC 商店,含赛利亚/铁匠等)。客户端确认框按下购买后发
						// CMD21:itemIndex=模板号、data=数量、shopIndex=itemshop.lst 商店号、
						// npcIndex=[NPC]、packetType=7/9/10、slotId=[item] 格号。
						// 商店号、NPC、格号、模板号四项必须与当前 PVF 商店目录同时对上才成交,
						// 单价/耐久/堆叠上限也全部取自该目录,不按客户端给的值臆造。
						request, err := characters.DecodeBuyRequest(plain)
						var shopItem catalog.ShopItem
						if err == nil {
							shopItem, err = shops.Item(request.Shop, int32(request.NPC), request.Slot, request.Template)
						}
						if err == nil && len(deferredBirth) > 0 {
							err = fmt.Errorf("buy request while the town actor is still loading")
						}
						if err == nil && marriageRules != nil {
							def, ok := catalogItem(request.Template)
							if ok {
								var lovePrice uint32
								needs := catalog.SectionTokens(def.Source, "[need material]")
								if len(needs) == 2 && needs[0].Type == 0 && needs[0].Value == 10002606 && needs[1].Type == 0 && needs[1].Value > 0 {
									lovePrice = uint32(needs[1].Value)
								}
								if lovePrice > 0 {
									if len(shopItem.PurchaseMaterials) > 0 && (len(shopItem.PurchaseMaterials) != 1 || shopItem.PurchaseMaterials[0].Template != 10002606 || shopItem.PurchaseMaterials[0].Amount != lovePrice) {
										err = fmt.Errorf("unsupported mixed wedding purchase materials")
									}
									if !medicineTown() {
										err = fmt.Errorf("wedding purchase requires town")
									}
									if request.Quantity == 0 {
										request.Quantity = 1
									}
									if request.Quantity > 9999 {
										err = fmt.Errorf("invalid wedding quantity")
									}
									var item characters.Item
									if err == nil {
										key := fmt.Sprintf("wedding-shop:%s:%d", base, binary.LittleEndian.Uint16(frame.Raw[11:13]))
										item, err = store.BuyMarriageItem(context.Background(), selected.ID, def, request.Quantity, lovePrice, key, plain)
									}
									if err != nil {
										if send(1, 21, characters.Refusal()) != nil {
											return
										}
										event(map[string]any{"kind": "wedding_shop_rejected", "error": err.Error()})
										continue
									}
									gold, e := store.Gold(context.Background(), selected.ID)
									if e != nil {
										return
									}
									secondary, e := store.SecondaryCurrency(context.Background(), selected.ID)
									if e != nil {
										return
									}
									cera, e := store.StoredCera(context.Background(), selected.ID)
									if e != nil {
										return
									}
									if send(1, 21, gamewire.BoughtItem(gold, item, secondary, cera)) != nil {
										return
									}
									items, e := store.Items(context.Background(), selected.ID)
									if e != nil {
										return
									}
									if send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
										return
									}
									if e = marriagePublish(context.Background(), store, selected.ID, townSession.Position.Town == 101 && townSession.Position.Area == 0, time.Now(), catalogItem, send); e != nil {
										return
									}
									continue
								}
							}
						}
						if err == nil && shopItem.PurchasePending != "" {
							err = fmt.Errorf("shop exchange not supported: %s", shopItem.PurchasePending)
						}
						if err == nil && shopItem.MinimumLevel > 0 && int32(selected.Level) < shopItem.MinimumLevel {
							err = fmt.Errorf("shop item requires level %d, character is %d", shopItem.MinimumLevel, selected.Level)
						}
						if err == nil {
							// 实测(2026-09-16,商店 15/(r)EquipmentShop7 格 9 装备):
							// 客户端装备购买把 data 发 0——这一格不是装备的数量。装备按
							// 目录里 stackable.lst/equipment.lst 的归属判定单件成交,
							// 可堆叠商品才用 data 作为数量。
							if request.Quantity == 0 {
								request.Quantity = 1
							}
						}
						var slotMin, slotMax uint16
						if err == nil && shopItem.Stackable {
							// 可堆叠商品必须放进它该在的那一页:[material] 121-176、
							// [waste] 65-120(与背包整理的格位规则同源)。未取证的
							// 种类宁可拒绝,也不能放进错页——那会让客户端判定
							// "该格不允许此物品",之后连拖动都做不了。
							var ok bool
							if slotMin, slotMax, ok = characters.StackableSlotRange(shopItem.Kind); !ok {
								err = fmt.Errorf("shop item %d kind %q has no sourced bag page", request.Template, shopItem.Kind)
							}
						}
						var purchased characters.PurchasedItem
						var gold uint32
						var secondaryCurrency uint32
						var preservedCera uint32
						if err == nil {
							secondaryCurrency, err = store.SecondaryCurrency(context.Background(), selected.ID)
						}
						if err == nil {
							preservedCera, err = store.StoredCera(context.Background(), selected.ID)
						}
						if err == nil {
							origin := fmt.Sprintf("shop:%d:%d:%d:%d", request.Shop, request.NPC, request.Slot, time.Now().UnixNano())
							if sharedMaterialActive {
								origin = fmt.Sprintf("shop:%s:%d", base, binary.LittleEndian.Uint16(frame.Raw[11:13]))
							}
							purchased, gold, err = store.BuyItem(context.Background(), selected.ID, origin, request, shopItem.Price, shopItem.Durability, shopItem.Stackable, shopItem.StackLimit, slotMin, slotMax, shopItem.PurchaseMaterials...)
						}
						if err != nil {
							event(map[string]any{"kind": "buy_rejected", "error": err.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							// 失败也要回包:与出售同样的教训,客户端在等待应答,
							// 不回包购买确认框会一直挂着。
							if send(1, 21, characters.Refusal()) != nil {
								return
							}
							message := strings.ReplaceAll(strings.ReplaceAll(itemUseRefusal(err, itemNames), "开启", "购买"), "礼盒", "材料或金币")
							if err == characters.ErrAbyssScaleLimit {
								message = "深渊之鳞套装自选礼盒每个角色累计限购12个，本次未扣金币。"
							}
							if body, e := gamewire.SystemNotice(uint16(selected.ID), message); e == nil {
								if send(0, 12, body) != nil {
									return
								}
							}
							continue
						}
						// 应答里已经带了成交物品的 212 字节记录,客户端据此加入背包;
						// 再补一份全背包快照会让客户端整表重建并跳到新物品所在页
						// (实测:买可堆叠物品后界面总跳到材料页),所以购买不再补发。
						if send(1, 21, gamewire.BoughtItem(gold, purchased.Item, secondaryCurrency, preservedCera)) != nil {
							return
						}
						if len(shopItem.PurchaseMaterials) > 0 {
							items, e := store.Items(context.Background(), selected.ID)
							if e != nil {
								return
							}
							if send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
								return
							}
							event(map[string]any{"kind": "shop_material_purchase_committed", "role": selected.ID, "template": request.Template, "quantity": request.Quantity, "materials": shopItem.PurchaseMaterials})
						}
						event(map[string]any{"kind": "buy_settled", "role": selected.ID, "shop": request.Shop, "npc": request.NPC, "slot": request.Slot, "template": request.Template, "quantity": request.Quantity, "spent": purchased.Spent, "gold": gold, "source_price": shopItem.Price, "durability": shopItem.Durability, "stackable": shopItem.Stackable, "script": shopItem.Script})
						if request.Template == characters.AbyssScaleBox && !sendAbyssScaleCounts(store, selected.ID, false, send, event) {
							return
						}
						continue
					}
					if login567 && selected != nil && frame.Kind == 1 && frame.ID == 593 && expertEnchant567Enabled {
						committed, err := expertEnchant567(store, *selected, plain, fmt.Sprintf("%s:%d", base, binary.LittleEndian.Uint16(frame.Raw[11:13])), medicineTown() && raid.roster.Key == 0, ordinaryEnchants, starter, qc.Source.Checksum, send)
						if err != nil {
							return
						}
						if committed {
							if questSession != nil {
								qp, err := questSession.Refresh()
								if err != nil {
									return
								}
								for _, p := range qp {
									if send(p.Kind, p.ID, p.Body) != nil {
										return
									}
								}
							}
							items, err := store.Items(context.Background(), selected.ID)
							if err != nil || !refreshActorDetail("expert_enchant", items, selected.ID, true) {
								return
							}
						}
						continue
					}
					if login567 && selected != nil && frame.Kind == 1 && (frame.ID == 236 || frame.ID == 240) && expertMachine567Enabled {
						if err := expertMachine567(store, *selected, frame.ID, plain, fmt.Sprintf("%s:%d:%d", base, frame.ID, binary.LittleEndian.Uint16(frame.Raw[11:13])), medicineTown() && raid.roster.Key == 0, send); err != nil {
							return
						}
						continue
					}
					if cn56 && selected != nil && frame.Kind == 1 && frame.ID == 2040 {
						if !danjinJars.handle(store, *selected, plain, binary.LittleEndian.Uint16(frame.Raw[11:13]), upgradeTickets, len(danjinBonuses) > 0 && medicineTown(), send, event) {
							return
						}
						continue
					}
					if login567 && selected != nil && frame.Kind == 1 && frame.ID == 1787 {
						inTown := townSession != nil && artifactTownReady567(selected.ID, townSession.Role.ID, townSession.Transient, len(deferredBirth) != 0, tutorialSession != nil && tutorialSession.Active) && artifactReturnReady567(selectorReturnPending, townActivationConfirmed, normalGate, landingPending, nextDungeon != nil)
						if !artifactSession.handle(store, pvfEquipment, *selected, plain, binary.LittleEndian.Uint16(frame.Raw[11:13]), inTown, send, event) {
							return
						}
						continue
					}
					if weiyangRules567 != nil && selected != nil && frame.Kind == 1 && frame.ID == 1783 {
						ready := c.Type == 69 && townSession != nil && townSession.Role.ID == selected.ID && townSession.Position.Town == 126 && len(deferredBirth) == 0 && !normalGate && !selectorReturnPending && !landingPending && nextDungeon == nil && (tutorialSession == nil || !tutorialSession.Active)
						if e := weiyangSelector567.handle(store, selected.ID, ready, weiyangRules567, plain, send, event); e != nil {
							return
						}
						continue
					}
					if login567 && selected != nil && frame.Kind == 1 && workshopOpts.enabled(frame.ID, plain) {
						if handled, e := workshopSession.handle(workshopOpts, store, *selected, base, frame.ID, binary.LittleEndian.Uint16(frame.Raw[11:13]), plain, medicineTown() && raid.roster.Key == 0, permanentItems, pvfArchive, pvfEquipment, workshopDisjointRules, workshopRecastRules, catalogItem, send, event); handled {
							if e != nil {
								event(map[string]any{"kind": "workshop567_delivery_error", "error": e.Error()})
								return
							}
							continue
						}
					}
					if login567 && selected != nil && frame.Kind == 1 && frame.ID == 2407 {
						if !emblemSession.handleEmblem567(store, *selected, upgradeTickets, plain, binary.LittleEndian.Uint16(frame.Raw[11:13]), medicineTown(), send, refreshActorDetail, event) {
							return
						}
						continue
					}
					if cn56 && selected != nil && frame.Kind == 1 && (frame.ID == 208 || frame.ID == 1122) {
						if cn567 && season567 != nil {
							if handled, e := season567.handleSewing567(store, *selected, base, frame.ID, plain, binary.LittleEndian.Uint16(frame.Raw[11:13]), medicineTown(), send); handled {
								event(map[string]any{"kind": "sewing_request", "role": selected.ID, "command": frame.ID, "reply_sent": e == nil})
								if e != nil {
									return
								}
								continue
							}
						}
						if err := handleDanjinSeal(store, *selected, base, frame.ID, plain, binary.LittleEndian.Uint16(frame.Raw[11:13]), len(danjinBonuses) > 0 && upgradeTickets != nil && medicineTown(), send); err != nil {
							return
						}
						continue
					}
					if selected != nil && len(weaponImprintRules) > 0 && frame.Kind == 1 && frame.ID == 2077 {
						packets, err := handleWeaponImprint567(store, *selected, plain, binary.LittleEndian.Uint16(frame.Raw[11:13]), medicineTown() && raid.roster.Key == 0, weaponImprintRules, pvfEquipment, weaponSkinAllowed567(starter, pvfEquipment, *selected, currentSkillTrees), time.Now())
						if err != nil {
							activity.report("weapon-imprint", err)
						}
						for _, p := range packets {
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
							event(map[string]any{"kind": p.Name, "role": selected.ID})
						}
						if err == nil {
							if items, e := store.Items(context.Background(), selected.ID); e == nil {
								if !refreshActorDetail("weapon_imprint", items, selected.ID, true) {
									return
								}
								if login567 && actorDetailRefreshed {
									if rows := wornRowsAfterActorDetail567(items); len(rows) != 0 {
										if send(0, 14, gamewire.SpaceItemUpdate(3, rows)) != nil {
											return
										}
										event(map[string]any{"kind": "weapon_imprint_worn_instance_state_refreshed", "role": selected.ID, "count": len(rows)})
									}
								}
							}
							if !reapplyWeaponSkin567("weapon_imprint") {
								return
							}
						}
						continue
					}
					if selected != nil && weaponSkins567 && frame.Kind == 1 && (frame.ID == 1592 || frame.ID == 507) && upgradeTickets != nil {
						if packets, handled, skinErr := weaponSkinAcquisition567(store, *selected, frame.ID, plain, binary.LittleEndian.Uint16(frame.Raw[11:13]), medicineTown() && raid.roster.Key == 0, pvfEquipment, upgradeTickets, weaponSkinAllowed567(starter, pvfEquipment, *selected, currentSkillTrees)); handled {
							if skinErr != nil {
								activity.report("weapon-skin-acquisition", skinErr)
							}
							for _, p := range packets {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
								event(map[string]any{"kind": p.Name, "role": selected.ID})
							}
							continue
						}
					}
					if login567 && selected != nil && frame.Kind == 1 && upgradeTickets != nil && (frame.ID == 211 || frame.ID == 212 || frame.ID == 507 && len(plain) >= 11 && binary.LittleEndian.Uint32(plain[7:]) == 375) {
						seq := binary.LittleEndian.Uint16(frame.Raw[11:13])
						town := medicineTown()
						prof, e := starter.Profession(selected.Profession)
						if e != nil {
							activity.report("disguise-job", e)
							continue
						}
						switch frame.ID {
						case 507:
							pkts, e := registerDisguiseToy567(store, *selected, prof.Job, upgradeTickets, plain, seq, town)
							if e != nil {
								activity.report("disguise-register", e)
							}
							for _, pkt := range pkts {
								if send(pkt.Kind, pkt.ID, pkt.Body) != nil {
									return
								}
								event(map[string]any{"kind": pkt.Name, "role": selected.ID})
							}
						case 211:
							active, replay, e := activateDisguiseToy567(store, *selected, prof.Job, upgradeTickets, plain, seq, town, time.Now())
							if e != nil {
								activity.report("disguise-activate", e)
							} else if !replay {
								disguiseState = active
								if !refreshDisguiseAppearance("disguise_activated") {
									return
								}
							}
						case 212:
							if !gamewire.ParseDisguiseClear567(plain) {
								activity.report("disguise-clear", fmt.Errorf("invalid C212 disguise clear"))
							} else if disguiseState.Role == selected.ID {
								disguiseState = activeDisguise567{}
								if !refreshDisguiseAppearance("disguise_cleared") {
									return
								}
							}
						}
						continue
					}
					if login567 && selected != nil && frame.Kind == 1 && frame.ID == 507 && upgradeTickets != nil {
						seq := binary.LittleEndian.Uint16(frame.Raw[11:13])
						town := medicineTown()
						inRaid := raid.roster.Key != 0 || raid.rule.Raid != 0
						// These operations share action numbers; every module must
						// claim only its true owned item template/PVF registration.
						packets, handled, skinErr := cutsceneEmoteRegistrationPackets567(store, *selected, cutsceneEmoteCatalog, upgradeTickets, plain, seq, town, inRaid)
						if !handled && skinErr == nil {
							job, _ := upgradeTickets.SelectionProfessionJob(selected.Profession)
							packets, handled, skinErr = registerDecorationSkin567(store, *selected, job, decorationSkinCatalog, upgradeTickets, plain, seq, town)
						}
						if !handled && skinErr == nil {
							packets, handled, skinErr = fonts567.handle(store, *selected, 507, plain, town, inRaid)
						}
						if handled || skinErr != nil {
							if skinErr != nil {
								activity.report("skin-registration", skinErr)
							}
							if len(packets) == 0 {
								if send(1, 507, shopMedicineRefusal507(plain)) != nil {
									return
								}
							}
							for _, pkt := range packets {
								if send(pkt.Kind, pkt.ID, pkt.Body) != nil {
									return
								}
								event(map[string]any{"kind": pkt.Name, "role": selected.ID})
							}
							continue
						}
					}
					if login567 && selected != nil && frame.Kind == 1 && frame.ID == 1565 && len(plain) >= 4 {
						category := binary.LittleEndian.Uint32(plain)
						if category == 2 || category == 6 {
							packets, handled, e := fonts567.handle(store, *selected, 1565, plain, medicineTown(), raid.roster.Key != 0 || raid.rule.Raid != 0)
							if e != nil {
								activity.report("font-selection", e)
							}
							if !handled || len(packets) == 0 {
								if send(1, 1565, characters.Refusal()) != nil {
									return
								}
							} else {
								for _, pkt := range packets {
									if send(pkt.Kind, pkt.ID, pkt.Body) != nil {
										return
									}
									event(map[string]any{"kind": pkt.Name, "role": selected.ID})
								}
							}
							continue
						}
						if category == 1 || category == 3 || category == 7 || category == 8 {
							var packets []entryPacket
							var skinErr error
							if !medicineTown() {
								skinErr = fmt.Errorf("skin selection requires loaded town actor")
							} else if category == 1 || category == 3 {
								packets, skinErr = cutsceneEmoteSelectPackets567(store, selected.ID, cutsceneEmoteCatalog, plain)
							} else if decorationSkinCatalog == nil {
								skinErr = fmt.Errorf("missing decoration skin catalog")
							} else {
								packets, _, skinErr = selectDecorationSkin567(store, selected.ID, decorationSkinCatalog, plain, true)
							}
							if skinErr != nil {
								activity.report("skin-selection", skinErr)
								if send(1, 1565, characters.Refusal()) != nil {
									return
								}
								continue
							}
							for _, pkt := range packets {
								if send(pkt.Kind, pkt.ID, pkt.Body) != nil {
									return
								}
								event(map[string]any{"kind": pkt.Name, "role": selected.ID, "category": category})
							}
							continue
						}
					}
					if login567 && frameSkinCatalog != nil && selected != nil && frame.Kind == 1 && frame.ID == 1565 && len(plain) >= 4 && binary.LittleEndian.Uint32(plain) == 0 {
						// Category0 is explicitly separate from weapon skins, mood
						// skins and all other legacy categories.
						contextKind, ids, e := gamewire.ParseFrameSkinSelection567(plain)
						var state characters.FrameSkinState567
						if e == nil && !medicineTown() {
							e = fmt.Errorf("frame skin selection requires loaded town actor")
						}
						if e == nil {
							state, e = store.SelectFrameSkins567(context.Background(), selected.ID, frameSkinCatalog.Defaults, frameSkinCatalog.RaidDefault, frameSkinCatalog.Family, contextKind, ids)
						}
						if e != nil {
							event(map[string]any{"kind": "frame_skin_selection_rejected", "role": selected.ID, "error": e.Error()})
							if send(1, 1565, characters.Refusal()) != nil {
								return
							}
							continue
						}
						active, e := gamewire.FrameSkinSelected567(state.Selected, state.Raid)
						if e != nil || send(0, 1546, active) != nil {
							return
						}
						ack, e := gamewire.FrameSkinAck567(plain)
						if e != nil || send(1, 1565, ack) != nil {
							return
						}
						event(map[string]any{"kind": "frame_skin_selected", "role": selected.ID, "selected": state.Selected, "raid": state.Raid})
						continue
					}
					if selected != nil && weaponSkins567 && frame.Kind == 1 && frame.ID == 1565 {
						eligible := weaponSkinAllowed567(starter, pvfEquipment, *selected, currentSkillTrees)
						requested, isWeapon, parseErr := parseWeaponSkinSelect567(plain)
						var before characters.WeaponSkinState567
						var beforeErr error
						if isWeapon && parseErr == nil {
							before, beforeErr = store.WeaponSkins567(context.Background(), selected.ID, eligible)
						}
						lobbyBusy := normalGate || landingPending || nextDungeon != nil || selectorReturnPending || len(deferredBirth) != 0 || (tutorialSession != nil && tutorialSession.Active) || raid.roster.Key != 0 || raid.battle != nil || conquest.key != 0 || (conquest.scene != nil && conquest.scene.Active) || legion.key != 0 || legion.inScene
						skinTown := medicineTown() || (login567 && weaponSkinLobby.ready(c.Type, *selected, townSession, lobbyBusy))
						if packets, handled, skinErr := handleWeaponSkinSelect567(store, *selected, plain, skinTown, eligible); handled {
							if skinErr != nil {
								activity.report("weapon-skin", skinErr)
							}
							for _, p := range packets {
								if skinErr == nil && p.ID == 1565 && beforeErr == nil {
									items, e := store.Items(context.Background(), selected.ID)
									if e == nil && weaponSkinNeedsAppearance567(before.Selected, requested, items) {
										// One actual selection change requires one visual profile in town.
										// The writer supplies resolved clone appearance and real fame;
										// no redundant profile for a repeated selection or reapply.
										appearance, e := gamewire.UserInfoBasic565WithEquipment(uint16(selected.ID), selected.Name, selected.Profession, selected.PackedGrowth(), selected.Level, validatedMigratedLooks(items))
										if e == nil && send(0, 2, appearance) != nil {
											return
										}
										event(map[string]any{"kind": "weapon_skin_town_visual_changed", "role": selected.ID, "before": before.Selected, "after": requested})
									}
								}
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
								event(map[string]any{"kind": p.Name, "role": selected.ID})
							}
							continue
						}
					}
					if selected != nil && proficiency567 && frame.Kind == 1 && frame.ID == 30 {
						if packets, handled, err := handleProficiency567(store, *selected, base, binary.LittleEndian.Uint16(frame.Raw[11:13]), plain, medicineTown(), proficiencyRules, gameplay, proficiencyCapsuleLookup567(upgradeTickets)); handled {
							if err != nil {
								event(map[string]any{"kind": "proficiency_use_error", "role": selected.ID, "error": err.Error()})
							}
							for _, p := range packets {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
								event(map[string]any{"kind": p.Name, "role": selected.ID})
							}
							continue
						}
					}
					if login567 && selected != nil && frame.Kind == 1 && frame.ID == 857 {
						// The appearance slot is not a stat-bearing aura slot.
						// Preserve a previously migrated unlock and consume the
						// real voucher only in the first successful transaction.
						ctx := context.Background()
						source, e := gamewire.ParseAuraSlot567(plain)
						code := uint16(1)
						if e == nil && medicineTown() && raid.roster.Key == 0 && gamewire.IsEntry565ActorDetail(actorDetailEntryBody) {
							var bagSlot uint16
							var consumed bool
							bagSlot, consumed, e = store.UnlockAuraAppearance567(ctx, selected.ID, source)
							if e == nil {
								flags, flagErr := store.EquipmentSlotFlags(ctx, selected.ID)
								if flagErr != nil {
									event(map[string]any{"kind": "aura_slot_flags_error", "role": selected.ID, "error": flagErr.Error()})
									return
								}
								if flagErr = gamewire.SetActorDetailEquipmentSlots565(actorDetailEntryBody, flags); flagErr != nil {
									event(map[string]any{"kind": "aura_slot_flags_error", "role": selected.ID, "error": flagErr.Error()})
									return
								}
								if consumed {
									if !refreshWorn("aura_slot_unlocked", map[string]any{"voucher_slot": bagSlot, "consumed": true}) {
										return
									}
								} else {
									latest, listErr := store.Items(ctx, selected.ID)
									if listErr != nil {
										event(map[string]any{"kind": "aura_slot_items_error", "role": selected.ID, "error": listErr.Error()})
										return
									}
									if !refreshActorDetail("aura_slot_restored", latest, selected.ID, true) {
										return
									}
								}
								code = 0
								event(map[string]any{"kind": "aura_appearance_slot_unlocked", "role": selected.ID, "consumed": consumed, "flags": flags})
							}
						} else if e == nil {
							e = fmt.Errorf("aura appearance unlock requires loaded town actor")
						}
						if e != nil {
							event(map[string]any{"kind": "aura_slot_unlock_rejected", "role": selected.ID, "error": e.Error()})
						}
						if send(1, 857, gamewire.AuraSlotResult567(code)) != nil {
							return
						}
						continue
					}
					if login567 && *avatarPresetWire567 && selected != nil && frame.Kind == 1 && frame.ID == 507 && len(plain) >= 11 && binary.LittleEndian.Uint32(plain[7:]) == 213 {
						slot, e := gamewire.ParseAvatarPresetExpand567(plain)
						code := uint16(1)
						var state characters.AvatarPresetState567
						if e == nil && medicineTown() && raid.roster.Key == 0 && upgradeTickets != nil {
							prof, e := starter.Profession(selected.Profession)
							if e == nil {
								ctx := context.Background()
								now := time.Now()
								seq := binary.LittleEndian.Uint16(frame.Raw[11:13])
								state, e = store.ExpandAvatarPreset567(ctx, selected.ID, slot, fmt.Sprintf("avatar-preset-expand:%s:%d", base, seq), plain, now, func(id uint32, lv byte, qty uint32, raw []byte) (byte, time.Duration, error) {
									return upgradeTickets.CheckAvatarPresetTicket567(id, int(lv), prof.Job, qty, raw, now)
								})
								if e == nil {
									code = 0
								}
							}
						}
						if send(1, 507, gamewire.AvatarPresetExpandReply567(slot, code)) != nil {
							return
						}
						if code == 0 {
							items, e := store.Items(context.Background(), selected.ID)
							if e != nil {
								return
							}
							row := gamewire.EmptyItemRecord(slot)
							for _, it := range items {
								if it.Space == 0 && it.Slot == slot {
									row = gamewire.StoredItemRecord(it)
									break
								}
							}
							if send(0, 14, gamewire.SpaceItemUpdate(0, []gamewire.SpaceRow{{Record: row}})) != nil {
								return
							}
							if body, e := avatarPresetSnapshot(store, selected.ID, state, nil); e == nil {
								if send(0, 1585, body) != nil {
									return
								}
							}
						}
						continue
					}
					if login567 && *moodWire567 && selected != nil && frame.Kind == 1 && frame.ID == 507 && len(plain) >= 11 && binary.LittleEndian.Uint32(plain[7:]) == 262 {
						slot, e := gamewire.ParseMoodUnlock567(plain)
						code := uint16(1)
						if e == nil && medicineTown() && upgradeTickets != nil {
							prof, e := starter.Profession(selected.Profession)
							if e == nil {
								seq := binary.LittleEndian.Uint16(frame.Raw[11:13])
								now := time.Now()
								_, _, e = store.RegisterMood567(context.Background(), selected.ID, moodRules, slot, fmt.Sprintf("mood507:%s:%d", base, seq), plain, func(item uint32, level byte, quantity uint32, state []byte) (uint16, error) {
									return upgradeTickets.CheckMoodTicket567(item, moodRules, int(level), prof.Job, quantity, state, now)
								})
								if e == nil {
									code = 0
								} else if e == characters.ErrMoodOwned567 {
									code = 20
								}
							}
						}
						if send(1, 507, gamewire.MoodUnlockReply567(slot, code)) != nil {
							return
						}
						if code == 0 {
							state, e := store.Mood567(context.Background(), selected.ID, moodRules, nil)
							if e != nil || send(0, 1545, gamewire.MoodOwned567(state.Owned)) != nil {
								return
							}
							items, e := store.Items(context.Background(), selected.ID)
							if e != nil {
								return
							}
							row := gamewire.EmptyItemRecord(slot)
							for _, it := range items {
								if it.Space == 0 && it.Slot == slot {
									row = gamewire.StoredItemRecord(it)
									break
								}
							}
							if send(0, 14, gamewire.SpaceItemUpdate(0, []gamewire.SpaceRow{{Record: row}})) != nil {
								return
							}
						}
						continue
					}
					if cn56 && selected != nil && frame.Kind == 1 && isVaultCommandCN(store, frame.ID, plain) {
						packets, vaultErr := vaultSession.apply(store, selected.ID, frame.ID, binary.LittleEndian.Uint16(frame.Raw[11:13]), plain, medicineTown())
						if vaultErr != nil {
							event(map[string]any{"kind": "vault_command_rejected", "command": frame.ID, "error": vaultErr.Error()})
							if !rejectItem(frame.ID, vaultRefusalCN(frame.ID, plain), vaultErr.Error()) {
								return
							}
							continue
						}
						for _, packet := range packets {
							if send(packet.Kind, packet.ID, packet.Body) != nil {
								return
							}
						}
						event(map[string]any{"kind": "vault_command_committed", "command": frame.ID, "role": selected.ID})
						continue
					}
					if selected != nil && cn567 && frame.Kind == 1 && (frame.ID == 507 || frame.ID == 1565 || frame.ID == 44) {
						if login567 {
							if packets, handled, err := handleOdysseyItem(store, *selected, frame.ID, plain, medicineTown(), upgradeTickets, frameSkinCatalog); handled {
								if err != nil {
									activity.report("odyssey-item", err)
								}
								for _, p := range packets {
									if send(p.Kind, p.ID, p.Body) != nil {
										return
									}
									event(map[string]any{"kind": p.Name, "role": selected.ID})
								}
								continue
							}
						}
						if packets, handled, err := fonts567.handle(store, *selected, frame.ID, plain, medicineTown(), raid.roster.Key != 0); handled {
							if err != nil {
								activity.report("history-font", err)
							}
							for _, p := range packets {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
								event(map[string]any{"kind": p.Name, "role": selected.ID})
							}
							continue
						}
					}
					if login567 && selected != nil && frame.Kind == 1 && frame.ID == 44 && upgradeTickets != nil {
						if rule, ok := finiteRecoveryCandidate567(plain, upgradeTickets.StackableDef); ok {
							key := fmt.Sprintf("finite-recovery:%s:%d", base, binary.LittleEndian.Uint16(frame.Raw[11:13]))
							dungeon := tutorialSession != nil && tutorialSession.Active
							allowed := medicineTown() || dungeon && tutorialSession.Loaded && !tutorialSession.PlayerDead()
							var nightmareUse []characters.NightmareRecoveryUse
							if dungeon && tutorialSession.NightmareRecovery != nil {
								u := *tutorialSession.NightmareRecovery
								u.Unknown = false
								u.Receipt = key
								nightmareUse = append(nightmareUse, u)
							}
							packets, e := nativeRecoveryPackets567(store, selected.ID, plain, rule, key, allowed, time.Now(), nightmareUse...)
							if e != nil {
								event(map[string]any{"kind": "native_finite_recovery_rejected", "role": selected.ID, "template": rule.Template, "space": plain[2], "error": e.Error()})
								if !rejectItem(44, shopMedicineRefusal44(plain), medicineRefusal(e)) {
									return
								}
							} else {
								for _, pkt := range packets {
									if send(pkt.Kind, pkt.ID, pkt.Body) != nil {
										return
									}
									event(map[string]any{"kind": pkt.Name, "role": selected.ID, "template": rule.Template, "space": plain[2], "bytes": len(pkt.Body)})
								}
							}
							continue
						}
					}
					if selected != nil && frame.Kind == 1 && (frame.ID == 507 || frame.ID == 44) {
						var template uint32
						if frame.ID == 44 && len(plain) == 16 && plain[2] == 0 && plain[15] == 0 {
							template = binary.LittleEndian.Uint32(plain[7:])
						}
						dungeon := tutorialSession != nil && tutorialSession.Active
						if login567 {
							if protect, e := protectedDelezieVoucherUse567(store, selected.ID, upgradeTickets, frame.ID, plain); protect || e != nil {
								event(map[string]any{"kind": "delezie_voucher_use_preserved", "role": selected.ID, "command": frame.ID, "template": template, "error": fmt.Sprint(e)})
								refusal := shopMedicineRefusal44(plain)
								if frame.ID == 507 {
									refusal = shopMedicineRefusal507(plain)
								}
								if !rejectItem(frame.ID, refusal, "该旧版狄瑞吉成长券尚未匹配当前升级条件，道具已保留。") {
									return
								}
								continue
							}
						}
						if login567 && frame.ID == 44 {
							sceneReady := dungeon && tutorialSession != nil && tutorialSession.Loaded && !tutorialSession.CinematicOnly && !tutorialSession.PlayerDead()
							packets, handled, e := handleUnlimitedStatPotion567(store, selected.ID, upgradeTickets, plain, sceneReady, &medicineState, binary.LittleEndian.Uint16(frame.Raw[11:13]))
							if handled {
								if e != nil {
									event(map[string]any{"kind": "unlimited_stat_potion_rejected", "role": selected.ID, "template": template, "error": e.Error()})
									if !rejectItem(44, shopMedicineRefusal44(plain), itemUseRefusal(e, itemNames)) {
										return
									}
								} else {
									for _, p := range packets {
										if send(p.Kind, p.ID, p.Body) != nil {
											return
										}
									}
									event(map[string]any{"kind": "unlimited_stat_potion_applied", "role": selected.ID, "template": template, "dungeon": dungeon})
								}
								continue
							}
						}
						if login567 && frame.ID == 44 {
							packets, handled, e := handleStorageOwl567(store, selected.ID, upgradeTickets, plain, medicineTown() && raid.roster.Key == 0, accountVaultRules != nil, time.Now())
							if handled {
								if e != nil {
									event(map[string]any{"kind": "storage_owl_rejected", "role": selected.ID, "template": template, "error": e.Error()})
									if !rejectItem(44, shopMedicineRefusal44(plain), itemUseRefusal(e, itemNames)) {
										return
									}
								} else {
									for _, p := range packets {
										if send(p.Kind, p.ID, p.Body) != nil {
											return
										}
									}
									event(map[string]any{"kind": "storage_owl_applied", "role": selected.ID, "template": template})
								}
								continue
							}
						}
						if login567 && frame.ID == 507 && len(plain) == 80 && binary.LittleEndian.Uint32(plain[7:]) == 395 {
							_, oldSeasonFame := additionalAccountFame567.contributions(selected.ID, selected.Level)
							packets, err := oathXPReplay.handle(store, *selected, oathSeason, upgradeTickets, plain, permanentItems && medicineTown() && raid.roster.Key == 0, binary.LittleEndian.Uint16(frame.Raw[11:13]))
							if err != nil {
								event(map[string]any{"kind": "oath_xp_rejected", "role": selected.ID, "error": err.Error()})
								if !rejectItem(507, shopMedicineRefusal507(plain), err.Error()) {
									return
								}
								continue
							}
							for _, p := range packets {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
							}
							_, newSeasonFame := additionalAccountFame567.contributions(selected.ID, selected.Level)
							if oldSeasonFame != newSeasonFame {
								if !refreshWorn("season_fame_updated", map[string]any{"previous": oldSeasonFame, "current": newSeasonFame}) {
									return
								}
							}
							event(map[string]any{"kind": "oath_xp_applied", "role": selected.ID, "slot": binary.LittleEndian.Uint16(plain)})
							continue
						}
						if frame.ID == 507 && road != nil && isRoadSet507(plain) {
							body, err := roadSet507(road, store, *selected, plain, permanentItems && medicineTown() && raid.roster.Key == 0)
							if err != nil {
								event(map[string]any{"kind": "road_set_rejected", "role": selected.ID, "error": err.Error(), "request_hex": fmt.Sprintf("%x", plain)})
								if !rejectItem(507, shopMedicineRefusal507(plain), itemUseRefusal(err, itemNames)) {
									return
								}
								continue
							}
							items, err := store.Items(context.Background(), selected.ID)
							gold, gerr := store.Gold(context.Background(), selected.ID)
							if err != nil || gerr != nil || send(1, 507, body) != nil || send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
								return
							}
							event(map[string]any{"kind": "road_set_opened", "role": selected.ID, "slot": binary.LittleEndian.Uint16(plain)})
							continue
						}
						if frame.ID == 44 && cn56 && slotTicket44(template) {
							inTown := !dungeon && townSession != nil && questSession != nil && questSession.Role.ID == selected.ID &&
								!normalGate && !selectorReturnPending && !landingPending && nextDungeon == nil && len(deferredBirth) == 0
							packets, err := useSlotTicket44(store, *selected, plain, upgradeTickets, &qc, inTown)
							if err != nil {
								event(map[string]any{"kind": "slot_ticket_rejected", "role": selected.ID, "template": template, "error": err.Error()})
								if !rejectItem(44, shopMedicineRefusal44(plain), slotTicketNotice(err)) {
									return
								}
								continue
							}
							for _, p := range packets {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
							}
							updates, err := questSession.Refresh()
							if err != nil {
								event(map[string]any{"kind": "slot_ticket_refresh_error", "error": err.Error()})
								return
							}
							for _, p := range updates {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
							}
							items, err := store.Items(context.Background(), selected.ID)
							if err != nil || !refreshActorDetail("equipment_slot_unlocked", items, selected.ID, true) {
								return
							}
							event(map[string]any{"kind": "slot_ticket_used", "role": selected.ID, "template": template})
							continue
						}
						if frame.ID == 44 && eventExchangeRules != nil && ((eventExchangeRules.IsProduct(template) && !eventExchangeRules.Ready(template)) || (template == 490043861 && !dungeon)) {
							if !rejectItem(44, shopMedicineRefusal44(plain), "event item action unavailable") {
								return
							}
							continue
						}
						if frame.ID == 44 && specialShopAction(template) {
							if !rejectItem(44, shopMedicineRefusal44(plain), "该道具需要专用操作，当前无法直接使用。道具已保留。") {
								return
							}
							event(map[string]any{"kind": "shop_special_action_rejected", "role": selected.ID, "template": template})
							continue
						}
						if frame.ID == 507 || medicines.handles(template) {
							var packets []entryPacket
							var used, limit uint16
							var err error
							if dungeon && (!tutorialSession.Loaded || tutorialSession.PlayerDead()) {
								err = fmt.Errorf("dungeon not loaded or player dead")
							} else if frame.ID == 507 {
								packets, used, limit, err = medicines.use507(store, selected.ID, plain, fatiguePotions, dungeon, fmt.Sprintf("%s:%d", base, binary.LittleEndian.Uint16(frame.Raw[11:13])))
							} else {
								rule := medicines.client[template]
								if rule.TownSpeedPercent != 0 {
									if _, ok := gamewire.WithTownSpeed565(actorDetailEntryBody, uint16(selected.ID), rule.TownSpeedPercent); !ok || !medicineTown() {
										err = errTownMedicine
									}
								}
								if err == nil {
									var nightmareUse []characters.NightmareRecoveryUse
									if dungeon && tutorialSession.NightmareRecovery != nil {
										item, ok := catalogItem(template)
										rec, known := catalog.NightmareRecovery(item.Source)
										if !ok {
											known = false
										}
										if rule.RecoveryEffect == 1118 || rule.RecoveryEffect == 1119 {
											rec, known = true, true
										}
										if rec || !known {
											u := *tutorialSession.NightmareRecovery
											u.Unknown = !known
											u.Receipt = fmt.Sprintf("%s:%d", base, binary.LittleEndian.Uint16(frame.Raw[11:13]))
											nightmareUse = append(nightmareUse, u)
										}
									}
									packets, used, limit, err = medicines.use44(store, selected.ID, plain, dungeon, &medicineState, binary.LittleEndian.Uint16(frame.Raw[11:13]), time.Now(), nightmareUse...)
								}
							}
							if err != nil {
								event(map[string]any{"kind": "shop_medicine_rejected", "role": selected.ID, "command": frame.ID, "template": template, "error": err.Error(), "request_hex": fmt.Sprintf("%x", plain)})
								body := shopMedicineRefusal44(plain)
								if frame.ID == 507 {
									body = shopMedicineRefusal507(plain)
								}
								if !rejectItem(frame.ID, body, medicineRefusal(err)) {
									return
								}
								continue
							}
							if limit != 0 {
								selected.FatigueUsed, selected.Fatigue = used, limit
								if tutorialSession != nil && tutorialSession.Role == selected.ID {
									tutorialSession.FatigueUsed, tutorialSession.FatigueLimit = used, limit
								}
								if townSession != nil && townSession.Role.ID == selected.ID {
									townSession.Role.FatigueUsed, townSession.Role.Fatigue = used, limit
								}
								if questSession != nil && questSession.Role.ID == selected.ID {
									questSession.Role.FatigueUsed, questSession.Role.Fatigue = used, limit
								}
							}
							for _, packet := range packets {
								if send(packet.Kind, packet.ID, packet.Body) != nil {
									return
								}
								event(map[string]any{"kind": packet.Name, "role": selected.ID, "template": template, "used": used, "limit": limit})
							}
							continue
						}
						if frame.ID == 44 && template != 0 && characters.IsInventoryTicket(template, upgradeTickets) {
							if !handleInventoryUpgrade(store, *selected, upgradeTickets, &starter, frame.ID, plain, cn56, dungeon, walletRows, send, event) {
								return
							}
							continue
						}
						if frame.ID == 44 && (store.IsShopContract(template) || store.DevilItem(template) || permanentItems && storeBooster(template)) {
							slot := binary.LittleEndian.Uint16(plain)
							var err error
							var granted []characters.BoosterGranted
							if raid.roster.Key != 0 && storeBoosterExcludesRaid(template) || dungeon && (!storeBoosterAllowsDungeon(template) || !tutorialSession.Loaded || tutorialSession.PlayerDead()) ||
								!dungeon && (townSession == nil || normalGate || selectorReturnPending || landingPending || nextDungeon != nil || len(deferredBirth) != 0) {
								err = fmt.Errorf("selection requires permanent items and town inventory")
							} else if store.DevilItem(template) {
								_, err = store.UseDevilItem(context.Background(), selected.ID, slot, template)
							} else if store.IsShopContract(template) {
								_, err = store.UseBagContract(context.Background(), selected.ID, slot, template)
							} else {
								_, granted, err = openStoreBooster(store, *selected, slot, template, 1, upgradeTickets)
							}
							if err != nil {
								event(map[string]any{"kind": "shop_use_rejected", "role": selected.ID, "template": template, "error": err.Error()})
								if !rejectItem(44, characters.Refusal(), itemUseRefusal(err, itemNames)) {
									return
								}
								continue
							}
							items, err := store.Items(context.Background(), selected.ID)
							gold, goldErr := store.Gold(context.Background(), selected.ID)
							if err != nil || goldErr != nil {
								return
							}
							row := gamewire.EmptyItemRecord(slot)
							if actual, ok := findSlotItem(items, 0, slot); ok {
								row = gamewire.StoredItemRecord(actual)
							}
							if send(1, 44, append([]byte{1}, plain[:11]...)) != nil ||
								send(0, 14, gamewire.ItemList(0, []gamewire.ItemRecord{row}, false)) != nil ||
								send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
								return
							}
							if (store.IsShopContract(template) || grantedContract(store, granted)) && sendShopContracts(store, selected.ID, send) != nil {
								return
							}
							if store.DevilItem(template) && !devil.refresh(selected.ID, true) {
								return
							}
							event(map[string]any{"kind": "shop_item_used", "role": selected.ID, "template": template, "grants": len(granted)})
							continue
						}
					}
					if selected != nil && frame.Kind == 1 && frame.ID == 400 {
						packets, err := upgradeVault55(store, selected.ID, plain, tutorialSession != nil && tutorialSession.Active)
						if err != nil {
							event(map[string]any{"kind": "vault_upgrade_rejected", "error": err.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							if send(1, 400, characters.Refusal()) != nil {
								return
							}
							notice, noticeErr := gamewire.SystemNotice(uint16(selected.ID), err.Error())
							if noticeErr != nil || send(0, 12, notice) != nil {
								return
							}
							continue
						}
						for _, packet := range packets {
							if send(packet.Kind, packet.ID, packet.Body) != nil {
								return
							}
							event(map[string]any{"kind": packet.Name, "role": selected.ID})
						}
						continue
					}
					if selected != nil && frame.Kind == 1 && frame.ID == 422 {
						if !handleInventoryUpgrade(store, *selected, upgradeTickets, &starter, frame.ID, plain, cn56, tutorialSession != nil && tutorialSession.Active, walletRows, send, event) {
							return
						}
						continue
					}
					if selected != nil && frame.Kind == 1 && frame.ID == commandUpgradeTicket {
						// 56.5.15.0 CMD80: upgrade/amplification ticket and 2B paid upgrade use.
						// 2A fixed/portable tickets + 2B paid/safe materials; 2C potion
						// bonuses are read by portable/paid non-safe rolls.
						if len(frame.Raw) < 37 || (len(frame.Raw)-13)%4 != 0 {
							event(map[string]any{"kind": "upgrade_80_silent_drop", "role": selected.ID,
								"frame_bytes": len(frame.Raw), "error": "op80 frame length gate (<37 or non-4-aligned)"})
							continue
						}
						frameSequence := uint16(0)
						if len(frame.Raw) >= 13 {
							frameSequence = binary.LittleEndian.Uint16(frame.Raw[11:13])
						}
						job := ""
						if prof, profErr := starter.Profession(selected.Profession); profErr == nil {
							job = prof.Job
						}
						outcome := processUpgradeTicket80(context.Background(), store, upgradeTickets, selected.ID, int(selected.Level), job, plain, frameSequence, time.Now(), nil)
						if send(1, frame.ID, outcome.Response) != nil {
							return
						}
						rewardEvents := make([]map[string]any, 0, len(outcome.Rewards))
						for _, reward := range outcome.Rewards {
							rewardEvents = append(rewardEvents, map[string]any{
								"slot": reward.Slot, "template": reward.Item, "count": reward.Count,
							})
						}
						baseEvent := map[string]any{
							"role": selected.ID, "frame_sequence": frameSequence,
							"request_hex": fmt.Sprintf("%x", plain), "response_hex": fmt.Sprintf("%x", outcome.Response),
							"key": outcome.Key, "request_hash": outcome.RequestHash,
							"mode": outcome.Mode, "method": outcome.Method,
							"previous_level": outcome.PreviousLevel, "new_level": outcome.NewLevel,
							"failure_result": outcome.OutputFailureResult, "won": outcome.Won,
							"chance": outcome.Chance, "roll": outcome.Roll,
							"source_slot": outcome.SourceSlot, "source_item": outcome.SourceItem,
							"source_before": outcome.SourceBefore, "remaining": outcome.Remaining,
							"consumed_protection_slot": outcome.ConsumedProtection,
							"protection_item":          outcome.ProtectionItem,
							"target_space":             outcome.TargetSpace, "target_slot": outcome.TargetSlot,
							"target_item": outcome.TargetItem, "gold": outcome.Gold,
							"paid": outcome.Paid, "safe": outcome.Safe,
							"chance_base": outcome.ChanceBase, "potion_item": outcome.PotionItem,
							"potion_bonus": outcome.PotionBonus, "gold_before": outcome.GoldBefore,
							"gold_cost":              outcome.GoldCost,
							"failure_counter_before": outcome.FailureCounterBefore,
							"failure_counter_after":  outcome.FailureCounterAfter,
							"material_count":         outcome.MaterialCount,
							"destroyed":              outcome.Destroyed,
							"rewards":                rewardEvents,
							"replayed":               outcome.Replayed,
						}
						switch {
						case outcome.Committed:
							baseEvent["kind"] = "upgrade_80_ok"
							event(baseEvent)
							if outcome.Replayed {
								event(map[string]any{"kind": "upgrade_80_replay", "role": selected.ID, "key": outcome.Key, "replayed": true,
									"response_hex": fmt.Sprintf("%x", outcome.Response)})
							}
						case outcome.Unsupported:
							baseEvent["kind"] = "upgrade_80_unsupported"
							baseEvent["error"] = outcome.Err
							event(baseEvent)
						case outcome.Rejected:
							baseEvent["kind"] = "upgrade_80_rejected"
							baseEvent["error"] = outcome.Err
							event(baseEvent)
						default:
							baseEvent["kind"] = "upgrade_80_failed"
							baseEvent["error"] = outcome.Err
							event(baseEvent)
						}
						if outcome.Committed && outcome.Destroyed && !outcome.Replayed {
							event(map[string]any{
								"kind": "upgrade_80_destroyed", "role": selected.ID,
								"target_space": outcome.TargetSpace, "target_slot": outcome.TargetSlot,
								"target_item":    outcome.TargetItem,
								"previous_level": outcome.PreviousLevel, "new_level": outcome.NewLevel,
								"failure_result": outcome.FailureResult,
								"gold_cost":      outcome.GoldCost,
								"material_item":  outcome.SourceItem, "material_count": outcome.MaterialCount,
								"rewards": rewardEvents, "guarantee": true,
							})
							notice := gamewire.EncodeDestructionNotice()
							if send(0, 488, notice) != nil {
								return
							}
							event(map[string]any{
								"kind": "upgrade_80_destruction_notice_sent", "role": selected.ID,
								"command": 488, "plain_bytes": len(notice),
							})
						}
						latest, listErr := store.Items(context.Background(), selected.ID)
						if listErr != nil {
							event(map[string]any{"kind": "upgrade_80_refresh_error", "role": selected.ID, "error": listErr.Error()})
							continue
						}
						goldNow, goldErr := store.Gold(context.Background(), selected.ID)
						if goldErr != nil {
							event(map[string]any{"kind": "upgrade_80_refresh_error", "role": selected.ID, "error": goldErr.Error()})
							goldNow = outcome.Gold
						}
						slots, hasSlots := gamewire.UpgradeTicketSlots(outcome.Response)
						bagsSent := false
						if outcome.Committed && hasSlots {
							for _, addr := range slots {
								if addr.Space == 0 && characters.IsSharedSlotCN(uint16(addr.Slot)) {
									if refreshMaterials() != nil {
										return
									}
									continue
								}
								var body []byte
								var slotErr error
								if addr.Space == 0 && addr.Slot == 0 {
									body, slotErr = gamewire.EncodeEquipmentEditGold(goldNow)
								} else {
									var state212 []byte
									if it, found := findSlotItem(latest, addr.Space, uint16(addr.Slot)); found {
										if addr.Space == 0 && it.ID == 0 {
											state212 = upgradeTicketVirtualStackState(it)
										} else {
											rec := gamewire.StoredItemRecord(it)
											state212 = append([]byte(nil), rec[:]...)
										}
									}
									body, slotErr = gamewire.EncodeEquipmentEditSlot(addr.Space, addr.Slot, state212)
								}
								if slotErr != nil {
									event(map[string]any{"kind": "upgrade_80_slot_error", "role": selected.ID, "space": addr.Space, "slot": addr.Slot, "error": slotErr.Error()})
									continue
								}
								if send(0, 14, body) != nil {
									return
								}
								event(map[string]any{"kind": "upgrade_80_slot_update", "role": selected.ID,
									"space": addr.Space, "slot": addr.Slot, "plain_bytes": len(body),
									"body_hex": fmt.Sprintf("%x", body)})
							}
						} else {
							snapshot := gamewire.MainInventorySnapshot(latest, goldNow)
							if send(0, 13, snapshot) != nil {
								return
							}
							bagsSent = true
							event(map[string]any{"kind": "upgrade_80_bags_snapshot", "role": selected.ID, "reason": "upgrade_80",
								"plain_bytes": len(snapshot), "gold": goldNow})
						}
						if outcome.TargetSpace == 3 {
							if basicBody, basicErr := gamewire.UserInfoBasic565WithEquipment(uint16(selected.ID), selected.Name, selected.Profession, selected.PackedGrowth(), selected.Level, validatedMigratedLooks(latest)); basicErr != nil {
								event(map[string]any{"kind": "upgrade_80_refresh_error", "role": selected.ID, "error": basicErr.Error()})
							} else if send(0, 2, basicBody) != nil {
								return
							} else {
								event(map[string]any{"kind": "actor_basic565_appearance_refreshed", "role": selected.ID, "reason": "upgrade_80", "plain_bytes": len(basicBody)})
							}
							xp, xpErr := store.TotalExperience(context.Background(), selected.ID)
							if xpErr != nil {
								event(map[string]any{"kind": "upgrade_80_refresh_error", "role": selected.ID, "error": xpErr.Error()})
							} else if packets, packetsErr := avatarVisualRefreshPackets(*selected, latest, actorDetailEntryBody, currentSkillTrees, xp); packetsErr != nil {
								event(map[string]any{"kind": "upgrade_80_refresh_error", "role": selected.ID, "error": packetsErr.Error()})
							} else {
								for _, p := range packets {
									if send(p.Kind, p.ID, p.Body) != nil {
										return
									}
									event(map[string]any{"kind": p.Name, "role": selected.ID, "reason": "upgrade_80", "plain_bytes": len(p.Body)})
								}
							}
						}
						bagRows := 0
						for _, item := range latest {
							if item.Space == 0 {
								bagRows++
							}
						}
						event(map[string]any{"kind": "upgrade_80_refreshed", "role": selected.ID,
							"target_space": outcome.TargetSpace, "target_slot": outcome.TargetSlot,
							"bag_rows": bagRows, "gold": goldNow, "bags_sent": bagsSent})
						continue
					}
					if login567 && *soleWire567 && selected != nil && frame.Kind == 1 && (frame.ID == 2289 || frame.ID == 2290 || frame.ID == 2475) {
						ctx := context.Background()
						response := make([]byte, 8)
						req, err := characters.ParseSole567(frame.ID, plain)
						if err == nil && !questSession.InDungeon {
							seq := uint16(0)
							if len(frame.Raw) >= 13 {
								seq = binary.LittleEndian.Uint16(frame.Raw[11:])
							}
							key := fmt.Sprintf("sole:%d:%d:%x", frame.ID, seq, plain)
							response, err = store.ChangeSole567(ctx, selected.ID, key, plain, req, soleRules567, solePrecisionGain567(), *soleUseVault567)
						}
						if err != nil || len(response) != 8 {
							response = make([]byte, 8)
						}
						event(map[string]any{"kind": "sole_equipment567", "op": frame.ID, "success": response[0] == 1})
						if frame.ID != 2475 || response[0] != 1 {
							if send(1, frame.ID, response) != nil {
								return
							}
						}
						if response[0] == 1 {
							latest, listErr := store.Items(ctx, selected.ID)
							gold, goldErr := store.Gold(ctx, selected.ID)
							if listErr == nil && goldErr == nil {
								if send(0, 13, gamewire.MainInventorySnapshot(latest, gold)) != nil {
									return
								}
							}
							if req.Space == 3 && frame.ID != 2290 {
								xp, e := store.TotalExperience(ctx, selected.ID)
								if listErr == nil && e == nil {
									if packets, e := avatarVisualRefreshPackets(*selected, latest, actorDetailEntryBody, currentSkillTrees, xp); e == nil {
										for _, p := range packets {
											if send(p.Kind, p.ID, p.Body) != nil {
												return
											}
										}
									}
								}
							}
							if frame.ID == 2475 {
								if send(1, frame.ID, response) != nil {
									return
								}
							}
						}
						continue
					}
					if login567 && *progressWire567 && selected != nil && frame.Kind == 1 && (frame.ID == 2364 || frame.ID == 2473) {
						ctx := context.Background()
						resp := make([]byte, 16)
						if frame.ID == 2364 {
							resp = resp[:8]
						}
						binary.LittleEndian.PutUint16(resp[1:], 19)
						req, err := characters.ParseProgress567(frame.ID, plain)
						var outcome characters.ProgressOutcome567
						if err == nil && townSession != nil && !questSession.InDungeon && (tutorialSession == nil || !tutorialSession.Active) && len(frame.Raw) >= 13 {
							key := fmt.Sprintf("progress:%d:%d:%x", frame.ID, binary.LittleEndian.Uint16(frame.Raw[11:]), plain)
							outcome, err = progressRules567.apply(ctx, store, *selected, key, frame.ID, plain, pvfEquipment, *soleUseVault567)
							if err == nil {
								resp = outcome.Response
							}
						}
						progressError := ""
						if err != nil {
							progressError = err.Error()
						} else if resp[0] != 1 {
							progressError = "operation not eligible in current context"
						}
						event(map[string]any{"kind": "progress_upgrade567", "op": frame.ID, "success": resp[0] == 1, "quality": outcome.Quality, "replayed": outcome.Replayed, "error": progressError})
						if send(1, frame.ID, resp) != nil {
							return
						}
						if resp[0] == 1 {
							latest, e := store.Items(ctx, selected.ID)
							gold, ge := store.Gold(ctx, selected.ID)
							if e == nil && ge == nil {
								if send(0, 13, gamewire.MainInventorySnapshot(latest, gold)) != nil {
									return
								}
							}
							if materialErr := refreshMaterials(); materialErr != nil {
								event(map[string]any{"kind": "progress_shared_refresh_error", "error": materialErr.Error()})
								return
							}
							if e == nil && req.Space == 3 {
								if !refreshActorDetail("progress_upgrade567", latest, selected.ID, true) || !refreshWorn("progress_upgrade567", map[string]any{"command": frame.ID}) || !sendArmory(selected.ID, latest) {
									return
								}
							}
						}
						continue
					}
					if login567 && *blackfangWire567 && selected != nil && frame.Kind == 1 && frame.ID == 271 {
						ctx := context.Background()
						resp := make([]byte, 8)
						resp[1] = 1
						if townSession != nil && !questSession.InDungeon && (tutorialSession == nil || !tutorialSession.Active) && len(frame.Raw) >= 13 {
							key := fmt.Sprintf("blackfang:%d:%x", binary.LittleEndian.Uint16(frame.Raw[11:]), plain)
							out, e := blackfangRules567.apply(ctx, store, *selected, key, plain, armory, upgradeTickets, *soleUseVault567)
							if e == nil {
								resp = out.Response
							}
						}
						event(map[string]any{"kind": "blackfang_upgrade567", "success": resp[0] == 1})
						if send(1, frame.ID, resp) != nil {
							return
						}
						if resp[0] == 1 {
							latest, e := store.Items(ctx, selected.ID)
							gold, ge := store.Gold(ctx, selected.ID)
							if e == nil && ge == nil {
								if send(0, 13, gamewire.MainInventorySnapshot(latest, gold)) != nil || !sendArmory(selected.ID, latest) {
									return
								}
							}
						}
						continue
					}
					if selected != nil && frame.Kind == 1 && frame.ID == commandEquipmentUpgrade {
						// 56.5.15.0 CMD2135: equipment upgrade via
						// etc/newrandomoption/equipmentupgrade.cos (mode 1/2).
						frameSequence := uint16(0)
						if len(frame.Raw) >= 13 {
							frameSequence = binary.LittleEndian.Uint16(frame.Raw[11:13])
						}
						engine := equipUpgradeEngine{catalog: equipmentUpgrade, store: store}
						outcome := engine.process(context.Background(), *selected, frameSequence, plain)
						if send(1, frame.ID, outcome.Response) != nil {
							return
						}
						materialEvents := make([]map[string]any, 0, len(outcome.Materials))
						for _, m := range outcome.Materials {
							materialEvents = append(materialEvents, map[string]any{
								"slot": m.Slot, "template": m.Template, "before": m.Before, "after": m.After,
							})
						}
						baseEvent := map[string]any{
							"role": selected.ID, "frame_sequence": frameSequence,
							"request_hex": outcome.RequestHex, "response_hex": fmt.Sprintf("%x", outcome.Response),
							"key": outcome.Key, "request_hash": outcome.HashHex,
							"mode": outcome.Mode, "space": outcome.Space, "slot": outcome.Slot,
							"target_item_id": outcome.TargetItemID, "source_item": outcome.SourceItem, "result_item": outcome.ResultItem,
							"state_before_hex": fmt.Sprintf("%x", outcome.StateBefore),
							"state_after_hex":  fmt.Sprintf("%x", outcome.StateAfter),
							"gold_before":      outcome.GoldBefore, "gold_cost": outcome.GoldCost, "gold_after": outcome.GoldAfter,
							"materials": materialEvents, "worn": outcome.Worn, "replayed": outcome.Replayed,
							"cleared_random_options": outcome.ClearedRandomOptions,
						}
						switch outcome.Status {
						case "ok":
							baseEvent["kind"] = "equip_upgrade_2135_ok"
							event(baseEvent)
						case "replay":
							baseEvent["kind"] = "equip_upgrade_2135_replay"
							event(baseEvent)
						default:
							baseEvent["error_code"] = outcome.ErrorCode
							baseEvent["error"] = outcome.Error
							if outcome.Status == "material_shortage" {
								baseEvent["kind"] = "equip_upgrade_2135_material_shortage"
							} else if outcome.Status == "rejected" {
								baseEvent["kind"] = "equip_upgrade_2135_rejected"
							} else {
								baseEvent["kind"] = "equip_upgrade_2135_failed"
							}
							event(baseEvent)
						}
						if outcome.Status != "ok" && outcome.Status != "replay" {
							continue
						}
						latest, listErr := store.Items(context.Background(), selected.ID)
						if listErr != nil {
							event(map[string]any{"kind": "equip_upgrade_2135_refresh_error", "role": selected.ID, "error": listErr.Error()})
							continue
						}
						goldNow, goldErr := store.Gold(context.Background(), selected.ID)
						if goldErr != nil {
							event(map[string]any{"kind": "equip_upgrade_2135_refresh_error", "role": selected.ID, "error": goldErr.Error()})
							goldNow = outcome.GoldAfter
						}
						snapshot := gamewire.MainInventorySnapshot(latest, goldNow)
						if send(0, 13, snapshot) != nil {
							return
						}
						event(map[string]any{"kind": "equip_upgrade_2135_bags_snapshot", "role": selected.ID,
							"reason": "equip_upgrade_2135", "plain_bytes": len(snapshot), "gold": goldNow})
						if outcome.Space == 3 {
							if basicBody, basicErr := gamewire.UserInfoBasic565WithEquipment(uint16(selected.ID), selected.Name, selected.Profession, selected.PackedGrowth(), selected.Level, validatedMigratedLooks(latest)); basicErr != nil {
								event(map[string]any{"kind": "equip_upgrade_2135_refresh_error", "role": selected.ID, "error": basicErr.Error()})
							} else if send(0, 2, basicBody) != nil {
								return
							} else {
								event(map[string]any{"kind": "actor_basic565_appearance_refreshed", "role": selected.ID, "reason": "equip_upgrade_2135", "plain_bytes": len(basicBody)})
							}
							xp, xpErr := store.TotalExperience(context.Background(), selected.ID)
							if xpErr != nil {
								event(map[string]any{"kind": "equip_upgrade_2135_refresh_error", "role": selected.ID, "error": xpErr.Error()})
							} else if packets, packetsErr := avatarVisualRefreshPackets(*selected, latest, actorDetailEntryBody, currentSkillTrees, xp); packetsErr != nil {
								event(map[string]any{"kind": "equip_upgrade_2135_refresh_error", "role": selected.ID, "error": packetsErr.Error()})
							} else {
								for _, p := range packets {
									if send(p.Kind, p.ID, p.Body) != nil {
										return
									}
									event(map[string]any{"kind": p.Name, "role": selected.ID, "reason": "equip_upgrade_2135", "plain_bytes": len(p.Body)})
								}
							}
						}
						bagRows := 0
						for _, item := range latest {
							if item.Space == 0 {
								bagRows++
							}
						}
						event(map[string]any{"kind": "equip_upgrade_2135_refreshed", "role": selected.ID,
							"mode": outcome.Mode, "space": outcome.Space, "slot": outcome.Slot,
							"result_item": outcome.ResultItem, "bag_rows": bagRows, "gold": goldNow})
						continue
					}
					if selected != nil && frame.Kind == 1 && frame.ID == commandEquipAmplify {
						// 56.5.15.0 CMD205: equipment amplification book use.
						// Stage-3 module01 implements [invest option], [reinvest option]
						// and [random invest upgrade option]; batch random stays refused.
						frameSequence := uint16(0)
						if len(frame.Raw) >= 13 {
							frameSequence = binary.LittleEndian.Uint16(frame.Raw[11:13])
						}
						outcome := processInvest205(context.Background(), store, amplification, selected.ID, plain, frameSequence, defaultAmplifyLevelRoller)
						if !outcome.Committed {
							reason := outcome.Reason
							if reason == 0 {
								reason = amplifyReasonDefault
							}
							if send(1, frame.ID, investRefusal(reason)) != nil {
								return
							}
							event(map[string]any{
								"kind": "amplify_205_rejected", "role": selected.ID, "reason": reason,
								"error": outcome.Err, "request_hex": fmt.Sprintf("%x", plain),
								"frame_sequence": frameSequence,
							})
							continue
						}
						if send(1, frame.ID, outcome.Response) != nil {
							return
						}
						event(map[string]any{
							"kind": "amplify_205_ok", "role": selected.ID, "replayed": outcome.Replayed,
							"frame_sequence": frameSequence, "request_hex": fmt.Sprintf("%x", plain),
							"response_hex": fmt.Sprintf("%x", outcome.Response),
							"source_slot":  outcome.Request.SourceSlot, "source_item": outcome.Request.SourceItem,
							"target_space": outcome.Request.TargetSpace, "target_slot": outcome.Request.TargetSlot,
							"target_item": outcome.Request.TargetItem, "option": outcome.Request.Option,
							"option_name": outcome.OptionName, "rarity": outcome.Rarity, "book_kind": outcome.Book.Kind,
							"remaining": outcome.Remaining, "reinforcement": outcome.Growth.Reinforcement,
							"amplify_type": outcome.Growth.AmplifyType, "amplify_value": outcome.Growth.AmplifyValue,
							"card": outcome.Growth.Card, "card_level": outcome.Growth.CardLevel,
						})
						// NOTI14 first row: source bag slot after deduction or deletion.
						var sourceRow gamewire.ItemRecord
						if outcome.Remaining == 0 {
							sourceRow = gamewire.EmptyItemRecord(uint16(outcome.Request.SourceSlot))
						} else {
							sourceAfter := outcome.SourceAfter
							sourceAfter.Space = 0
							sourceAfter.Slot = uint16(outcome.Request.SourceSlot)
							sourceAfter.Template = outcome.Request.SourceItem
							sourceAfter.Quantity = outcome.Remaining
							sourceRow = gamewire.StoredItemRecord(sourceAfter)
						}
						sourceBody := gamewire.SpaceItemUpdate(0, []gamewire.SpaceRow{{Record: sourceRow}})
						if send(0, 14, sourceBody) != nil {
							return
						}
						event(map[string]any{
							"kind": "amplify_205_slot_update", "role": selected.ID, "slot_kind": "source",
							"space": 0, "slot": outcome.Request.SourceSlot, "template": outcome.Request.SourceItem,
							"remaining": outcome.Remaining, "plain_bytes": len(sourceBody),
							"record_hex": fmt.Sprintf("%x", sourceRow[:]),
						})
						// NOTI14 second row: target equipment state (bag space 0 or worn space 3).
						targetSpace := byte(outcome.Request.TargetSpace)
						targetAfter := outcome.TargetAfter
						targetAfter.Space = targetSpace
						targetAfter.Slot = uint16(outcome.Request.TargetSlot)
						targetAfter.Template = outcome.Request.TargetItem
						targetRow, rowErr := gamewire.StoredItemRecordWithGrowth(targetAfter, outcome.TargetState)
						if rowErr != nil {
							event(map[string]any{"kind": "amplify_205_target_state_error", "role": selected.ID, "error": rowErr.Error()})
							continue
						}
						var targetBody []byte
						if targetSpace == 0 {
							targetBody = gamewire.SpaceItemUpdate(0, []gamewire.SpaceRow{{Record: targetRow}})
						} else {
							latest, listErr := store.Items(context.Background(), selected.ID)
							if listErr != nil {
								event(map[string]any{"kind": "amplify_205_refresh_error", "role": selected.ID, "error": listErr.Error()})
								continue
							}
							worn := spaceRowsFor(latest, 3)
							if login567 && actorDetailRefreshed {
								worn = wornRowsAfterActorDetail567(latest)
							}
							targetBody = gamewire.SpaceItemUpdate(3, worn)
						}
						if send(0, 14, targetBody) != nil {
							return
						}
						event(map[string]any{
							"kind": "amplify_205_slot_update", "role": selected.ID, "slot_kind": "target",
							"space": targetSpace, "slot": outcome.Request.TargetSlot, "template": outcome.Request.TargetItem,
							"plain_bytes": len(targetBody), "record_hex": fmt.Sprintf("%x", targetRow[:]),
							"reinforcement": outcome.Growth.Reinforcement, "amplify_type": outcome.Growth.AmplifyType,
							"amplify_value": outcome.Growth.AmplifyValue,
						})
						// Authoritative refresh: 56.5 worn appearance/stats when target is worn,
						// then main inventory snapshot (gold row + all space-0 rows).
						latest, listErr := store.Items(context.Background(), selected.ID)
						if listErr != nil {
							event(map[string]any{"kind": "amplify_205_refresh_error", "role": selected.ID, "error": listErr.Error()})
							continue
						}
						if targetSpace == 3 {
							if basicBody, basicErr := gamewire.UserInfoBasic565WithEquipment(uint16(selected.ID), selected.Name, selected.Profession, selected.PackedGrowth(), selected.Level, validatedMigratedLooks(latest)); basicErr != nil {
								event(map[string]any{"kind": "amplify_205_refresh_error", "role": selected.ID, "error": basicErr.Error()})
							} else if send(0, 2, basicBody) != nil {
								return
							} else {
								event(map[string]any{"kind": "actor_basic565_appearance_refreshed", "role": selected.ID, "reason": "amplify_205", "plain_bytes": len(basicBody)})
							}
							xp, xpErr := store.TotalExperience(context.Background(), selected.ID)
							if xpErr != nil {
								event(map[string]any{"kind": "amplify_205_refresh_error", "role": selected.ID, "error": xpErr.Error()})
							} else if packets, packetsErr := avatarVisualRefreshPackets(*selected, latest, actorDetailEntryBody, currentSkillTrees, xp); packetsErr != nil {
								event(map[string]any{"kind": "amplify_205_refresh_error", "role": selected.ID, "error": packetsErr.Error()})
							} else {
								for _, p := range packets {
									if send(p.Kind, p.ID, p.Body) != nil {
										return
									}
									event(map[string]any{"kind": p.Name, "role": selected.ID, "reason": "amplify_205", "plain_bytes": len(p.Body)})
								}
							}
						}
						gold, goldErr := store.Gold(context.Background(), selected.ID)
						if goldErr != nil {
							event(map[string]any{"kind": "amplify_205_refresh_error", "role": selected.ID, "error": goldErr.Error()})
							continue
						}
						bagRows := 0
						for _, item := range latest {
							if item.Space == 0 {
								bagRows++
							}
						}
						snapshot := gamewire.MainInventorySnapshot(latest, gold)
						if send(0, 13, snapshot) != nil {
							return
						}
						event(map[string]any{"kind": "amplify_205_refreshed", "role": selected.ID, "bag_rows": bagRows, "gold": gold, "plain_bytes": len(snapshot)})
						continue
					}
					if cn56 && selected != nil && frame.Kind == 1 && frame.ID == 272 && len(frame.Raw) >= 13 {
						ready := townSession != nil && !normalGate && len(deferredBirth) == 0 && (tutorialSession == nil || !tutorialSession.Active)
						seq := binary.LittleEndian.Uint16(frame.Raw[11:13])
						req, reply, replay, err := titleUses.apply(store, titleEnchants, ordinaryEnchants, starter, *selected, base, seq, plain, time.Now(), ready)
						if send(1, 272, reply) != nil {
							return
						}
						if err != nil {
							event(map[string]any{"kind": "enchant_rejected", "role": selected.ID, "error": err.Error()})
							if !sendRaid([]gamewire.RaidPacket{soloNotice(uint16(selected.ID), "附魔未生效，请在城镇检查宝珠限制、装备部位、等级及锁定状态。")}) {
								return
							}
							continue
						}
						channel := "title_enchant"
						if binary.LittleEndian.Uint16(reply[9:]) == 0 {
							channel = "ordinary_enchant"
						}
						event(map[string]any{"kind": channel + "_saved", "role": selected.ID, "space": req.TargetSpace, "slot": req.TargetSlot, "pool": binary.LittleEndian.Uint16(reply[9:]), "index": reply[11], "replayed": replay})
						items, err := store.Items(context.Background(), selected.ID)
						if err != nil {
							event(map[string]any{"kind": channel + "_refresh_error", "role": selected.ID, "error": err.Error()})
							return
						}
						if !sendRaid(titleSlotUpdates(req, items)) || req.TargetSpace == 3 && !refreshActorDetail(channel, items, selected.ID, true) {
							return
						}
						continue
					}
					if login567 && *sortLock567 == "true" && selected != nil && frame.Kind == 1 && (frame.ID == 705 || frame.ID == 706) {
						space, slot, _ := gamewire.DecodeSortLock567(plain)
						seq := uint16(0)
						if len(frame.Raw) >= 13 {
							seq = binary.LittleEndian.Uint16(frame.Raw[11:13])
						}
						result, err := processSortLock567(context.Background(), store, selected.ID, frame.ID, plain, seq, base)
						if err != nil {
							event(map[string]any{"kind": "sort_lock_rejected", "role": selected.ID, "command": frame.ID, "error": err.Error()})
							if send(1, frame.ID, gamewire.EncodeSortLock567(space, slot, false)) != nil {
								return
							}
							continue
						}
						if send(1, frame.ID, result.Response) != nil {
							return
						}
						if space == 2 {
							capacity, items, err := store.Vault(context.Background(), selected.ID)
							if err != nil {
								continue
							}
							rows := make([]gamewire.ItemRecord, 0, len(items))
							for _, item := range items {
								rows = append(rows, gamewire.StoredItemRecord(item))
							}
							if send(0, 13, gamewire.PersonalVault(capacity, rows)) != nil {
								return
							}
						} else {
							items, err := store.Items(context.Background(), selected.ID)
							if err != nil {
								continue
							}
							if item, ok := findSlotItem(items, space, slot); ok {
								row := gamewire.StoredItemRecord(item)
								body, err := gamewire.EncodeEquipmentEditSlot(space, int16(slot), row[:])
								if err == nil && send(0, 14, body) != nil {
									return
								}
							}
						}
						event(map[string]any{"kind": "sort_lock_saved", "role": selected.ID, "command": frame.ID, "space": space, "slot": slot})
						continue
					}
					if login567 && selected != nil && frame.Kind == 1 && (frame.ID == 2259 || *equipmentUtility567 == "true" && (frame.ID == 23 || frame.ID == 1722)) {
						inTown := townSession != nil && !normalGate && !selectorReturnPending && !landingPending && nextDungeon == nil && len(deferredBirth) == 0 && (tutorialSession == nil || !tutorialSession.Active)
						var outcome characters.EnhanceResult
						var err error
						seq := uint16(0)
						if len(frame.Raw) >= 13 {
							seq = binary.LittleEndian.Uint16(frame.Raw[11:13])
						}
						if !inTown {
							err = fmt.Errorf("equipment utility requires town")
						} else if frame.ID == 23 {
							outcome, err = processCouponRepair567(context.Background(), store, *selected, starter, pvfEquipment, upgradeTickets, plain, seq)
						} else if frame.ID == 1722 {
							outcome, err = processInheritance567(context.Background(), store, *selected, starter, pvfEquipment, inheritance567, plain, seq)
						} else {
							outcome, err = processAwaken567(context.Background(), store, *selected, pvfEquipment, awakening567, plain, seq, base)
						}
						if err != nil {
							event(map[string]any{"kind": "equipment_utility_rejected", "role": selected.ID, "command": frame.ID, "error": err.Error()})
							n := 8
							if frame.ID == 23 {
								n = 16
							}
							response := make([]byte, n)
							if frame.ID != 2259 {
								binary.LittleEndian.PutUint16(response[1:], 19)
							}
							if send(1, frame.ID, response) != nil {
								return
							}
							if frame.ID == 2259 {
								if notice, buildErr := gamewire.AwakeningFailureNotice567(awakenFailureNotice567(err)); buildErr == nil && send(0, 488, notice) != nil {
									return
								}
							}
							continue
						}
						var awakeReq gamewire.AwakenRequest567
						if frame.ID == 2259 {
							// Native success path: refresh the actual committed
							// target before S2259, never the stale request row.
							awakeReq, _ = gamewire.DecodeAwaken567(plain)
							if current, e := store.Items(context.Background(), selected.ID); e == nil {
								if item, ok := findSlotItem(current, awakeReq.Space, awakeReq.Slot); ok && item.ID > 0 && (awakeReq.Reset || item.Template == awakeReq.Result) {
									for _, row := range spaceRowsFor([]characters.Item{item}, awakeReq.Space) {
										if send(0, 14, gamewire.SpaceItemUpdate(awakeReq.Space, []gamewire.SpaceRow{row})) != nil {
											return
										}
									}
								}
							}
						}
						if send(1, frame.ID, outcome.Response) != nil {
							return
						}
						event(map[string]any{"kind": "equipment_utility_committed", "role": selected.ID, "command": frame.ID, "replayed": outcome.Replayed})
						latest, err := store.Items(context.Background(), selected.ID)
						if err != nil {
							continue
						}
						gold, err := store.Gold(context.Background(), selected.ID)
						if err != nil {
							continue
						}
						if send(0, 13, gamewire.MainInventorySnapshot(latest, gold)) != nil {
							return
						}
						if frame.ID == 2259 {
							if materialErr := refreshMaterials(); materialErr != nil {
								event(map[string]any{"kind": "equipment_awaken_shared_refresh_error", "error": materialErr.Error()})
								return
							}
							if eventInventoryActive {
								rows, rev, eventErr := store.EventAccountInventory567(context.Background(), selected.ID)
								if eventErr != nil {
									event(map[string]any{"kind": "equipment_awaken_event_refresh_error", "error": eventErr.Error()})
									return
								}
								payload, eventErr := eventInventorySnapshot567(rows)
								if eventErr != nil || send(0, 13, payload) != nil {
									return
								}
								eventInvRole, eventInvRevision = selected.ID, rev
							}
							if awakeReq.Space == 3 {
								if !refreshWorn("equipment_awaken567", map[string]any{"command": frame.ID}) {
									return
								}
							} else if oathRules != nil {
								if !sendOath(selected.ID, nil) {
									return
								}
							}
							if !sendArmory(selected.ID, latest) {
								return
							}
							continue
						}

						xp, err := store.TotalExperience(context.Background(), selected.ID)
						if err != nil {
							continue
						}
						packets, err := equipmentRefreshFramesCN(*selected, latest, actorDetailEntryBody, currentSkillTrees, xp)
						if err != nil {
							event(map[string]any{"kind": "equipment_utility_refresh_error", "role": selected.ID, "error": err.Error()})
							continue
						}
						for _, p := range packets {
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
						}
						continue
					}
					if selected != nil && frame.Kind == 1 && frame.ID == commandEquipForge {
						// 56.5.15.0 CMD430: equipment forging (normal material,
						// fixed forging ticket, portable forge). The receipt is
						// 16B on success/normal failure and 4B on validation or
						// commit exceptions.
						frameSequence := uint16(0)
						if len(frame.Raw) >= 13 {
							frameSequence = binary.LittleEndian.Uint16(frame.Raw[11:13])
						}
						if tutorialSession != nil && tutorialSession.Active {
							outcome := forge430Outcome{Response: gamewire.EncodeForgeFailure(gamewire.ForgeFailureCode), Rejected: true, Err: "Forging requires town"}
							if send(1, frame.ID, outcome.Response) != nil {
								return
							}
							event(map[string]any{"kind": "forge_430_rejected", "role": selected.ID, "error": outcome.Err,
								"request_hex": fmt.Sprintf("%x", plain), "response_hex": fmt.Sprintf("%x", outcome.Response)})
							continue
						}
						job := ""
						if prof, profErr := starter.Profession(selected.Profession); profErr == nil {
							job = prof.Job
						}
						outcome := processForge430(context.Background(), store, forgeCatalog, selected.ID, int(selected.Level), job, int(selected.Growth), plain, frameSequence, time.Now(), nil)
						if send(1, frame.ID, outcome.Response) != nil {
							return
						}
						baseEvent := map[string]any{
							"role": selected.ID, "frame_sequence": frameSequence,
							"request_hex": fmt.Sprintf("%x", plain), "response_hex": fmt.Sprintf("%x", outcome.Response),
							"key": outcome.Key, "request_hash": outcome.RequestHash,
							"path": outcome.Path, "mode": outcome.Request.Mode,
							"previous_level": outcome.PreviousLevel, "new_level": outcome.NewLevel,
							"won": outcome.Won, "roll": outcome.Roll, "weight": outcome.Weight,
							"target_space": outcome.Request.Space, "target_slot": outcome.Request.Slot,
							"target_item":   outcome.Request.Item,
							"material_slot": outcome.Request.MaterialSlot, "material_item": outcome.MaterialItem,
							"material_before": outcome.MaterialBefore, "remaining": outcome.Remaining,
							"replayed": outcome.Replayed,
						}
						switch {
						case outcome.Committed:
							baseEvent["kind"] = "forge_430_ok"
							event(baseEvent)
							if outcome.Replayed {
								event(map[string]any{"kind": "forge_430_replay", "role": selected.ID, "key": outcome.Key, "replayed": true,
									"response_hex": fmt.Sprintf("%x", outcome.Response)})
							}
						case outcome.Rejected:
							baseEvent["kind"] = "forge_430_rejected"
							baseEvent["error"] = outcome.Err
							event(baseEvent)
						default:
							baseEvent["kind"] = "forge_430_failed"
							baseEvent["error"] = outcome.Err
							event(baseEvent)
						}
						latest, listErr := store.Items(context.Background(), selected.ID)
						if listErr != nil {
							event(map[string]any{"kind": "forge_430_refresh_error", "role": selected.ID, "error": listErr.Error()})
							continue
						}
						goldNow, goldErr := store.Gold(context.Background(), selected.ID)
						if goldErr != nil {
							event(map[string]any{"kind": "forge_430_refresh_error", "role": selected.ID, "error": goldErr.Error()})
							continue
						}
						resp := outcome.Response
						receipt16 := outcome.Committed && len(resp) == 16 && resp[0] == 1
						targetSpace := outcome.Request.Space
						if receipt16 {
							targetSpace = resp[10]
						}
						if receipt16 {
							targetSlot := int16(binary.LittleEndian.Uint16(resp[11:13]))
							materialSlot := int16(binary.LittleEndian.Uint16(resp[1:3]))
							remaining := binary.LittleEndian.Uint32(resp[3:7])
							// NOTI14 #1: target equipment row (post-forge state, including offset 87).
							if target, found := findSlotItem(latest, targetSpace, uint16(targetSlot)); !found || target.ID <= 0 {
								event(map[string]any{"kind": "forge_430_slot_error", "role": selected.ID, "slot_kind": "target", "error": "target missing after forge", "space": targetSpace, "slot": targetSlot})
							} else {
								rec := gamewire.StoredItemRecord(target)
								state212 := append([]byte(nil), rec[:]...)
								body, slotErr := gamewire.EncodeEquipmentEditSlot(targetSpace, targetSlot, state212)
								if slotErr != nil {
									event(map[string]any{"kind": "forge_430_slot_error", "role": selected.ID, "slot_kind": "target", "error": slotErr.Error()})
								} else if send(0, 14, body) != nil {
									return
								} else {
									event(map[string]any{"kind": "forge_430_slot_update", "role": selected.ID, "slot_kind": "target",
										"space": targetSpace, "slot": targetSlot, "template": target.Template,
										"plain_bytes": len(body), "body_hex": fmt.Sprintf("%x", body),
										"forging_level": outcome.NewLevel})
								}
							}
							// NOTI14 #2: material row. When count reaches zero, C#
							// forging:true emits an all-zero 212B row (never the -1 delete marker).
							if remaining == 0 {
								state212 := make([]byte, 212)
								body, slotErr := gamewire.EncodeEquipmentEditSlot(0, materialSlot, state212)
								if slotErr != nil {
									event(map[string]any{"kind": "forge_430_slot_error", "role": selected.ID, "slot_kind": "material", "error": slotErr.Error()})
								} else if send(0, 14, body) != nil {
									return
								} else {
									event(map[string]any{"kind": "forge_430_slot_update", "role": selected.ID, "slot_kind": "material",
										"space": 0, "slot": materialSlot, "remaining": 0, "zero_row": true,
										"plain_bytes": len(body), "body_hex": fmt.Sprintf("%x", body)})
								}
							} else if material, found := findSlotItem(latest, 0, uint16(materialSlot)); !found || material.Template == 0 {
								event(map[string]any{"kind": "forge_430_slot_error", "role": selected.ID, "slot_kind": "material", "error": "material missing after forge", "slot": materialSlot})
							} else {
								rec := gamewire.StoredItemRecord(material)
								state212 := append([]byte(nil), rec[:]...)
								body, slotErr := gamewire.EncodeEquipmentEditSlot(0, materialSlot, state212)
								if slotErr != nil {
									event(map[string]any{"kind": "forge_430_slot_error", "role": selected.ID, "slot_kind": "material", "error": slotErr.Error()})
								} else if send(0, 14, body) != nil {
									return
								} else {
									event(map[string]any{"kind": "forge_430_slot_update", "role": selected.ID, "slot_kind": "material",
										"space": 0, "slot": materialSlot, "template": material.Template, "remaining": remaining,
										"plain_bytes": len(body), "body_hex": fmt.Sprintf("%x", body)})
								}
							}
						}
						// Cn115ForgingHandler calls RefreshAsync unconditionally after
						// op430, for bag (space 0) and worn (space 3) targets alike.
						// A 16B receipt (array[0]==1, including normal failure [8]=1)
						// already sent its NOTI14 target/material rows; only the 4B
						// failure path falls back to the full NOTI13 bag snapshot.
						// Blueprint order on that fallback is SendBagsAsync before
						// RefreshAsync.
						if !receipt16 {
							snapshot := gamewire.MainInventorySnapshot(latest, goldNow)
							if send(0, 13, snapshot) != nil {
								return
							}
							event(map[string]any{"kind": "forge_430_bags_snapshot", "role": selected.ID,
								"reason": "forge_430", "receipt16": receipt16, "plain_bytes": len(snapshot), "gold": goldNow})
						}
						xp, xpErr := store.TotalExperience(context.Background(), selected.ID)
						if xpErr != nil {
							event(map[string]any{"kind": "forge_430_refresh_error", "role": selected.ID, "error": xpErr.Error()})
						} else if packets, packetsErr := equipmentRefreshFramesCN(*selected, latest, actorDetailEntryBody, currentSkillTrees, xp); packetsErr != nil {
							event(map[string]any{"kind": "forge_430_refresh_error", "role": selected.ID, "error": packetsErr.Error()})
						} else {
							for _, p := range packets {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
								event(map[string]any{"kind": p.Name, "role": selected.ID, "reason": "forge_430", "plain_bytes": len(p.Body)})
							}
						}
						bagRows := 0
						for _, item := range latest {
							if item.Space == 0 {
								bagRows++
							}
						}
						event(map[string]any{"kind": "forge_430_refreshed", "role": selected.ID,
							"target_space": targetSpace, "target_slot": outcome.Request.Slot,
							"material_slot": outcome.Request.MaterialSlot, "bag_rows": bagRows,
							"gold": goldNow, "receipt16": receipt16, "noti13_sent": !receipt16})
						continue
					}
					if selected != nil && frame.ID == 510 && frame.Kind == 1 {
						inTown := townSession != nil && !normalGate && !selectorReturnPending && !landingPending &&
							nextDungeon == nil && len(deferredBirth) == 0 && (tutorialSession == nil || !tutorialSession.Active)
						result, useErr := packages510.use(store, selected.ID, plain, inTown, catalogItem, openFixedPackage, avatarPackageSource{selectionSource{itemNames, upgradeTickets, pvfEquipment}, starter, *selected})
						logRow := map[string]any{"kind": "package_opened", "command": 510, "role": selected.ID,
							"slot": result.slot, "template": result.template, "grants": len(result.grants)}
						if useErr != nil {
							logRow["kind"], logRow["error"] = "package_rejected", useErr.Error()
						}
						event(logRow)
						packets, err := result.notifications(store, selected.ID, useErr)
						if err != nil {
							event(map[string]any{"kind": "package_snapshot_error", "command": 510, "error": err.Error()})
							return
						}
						for _, p := range packets {
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
						}
						if useErr == nil && store.DevilItem(result.template) && !devil.refresh(selected.ID, true) {
							return
						}
						if useErr == nil && grantedContract(store, result.grants) && sendShopContracts(store, selected.ID, send) != nil {
							return
						}
						continue
					}
					if selected != nil && frame.ID == 44 && frame.Kind == 1 && (tutorialSession == nil || !tutorialSession.Active) {
						// CMD44 ENUM_CMDPACKET_USE_STACKABLE:使用道具。
						//   - 普通消耗品(药水):效果由客户端按 PVF 自己结算,服务端只扣一格;
						//   - 开箱道具([stackable type] [booster]):按 `[booster info]` 的
						//     权重表抽奖,扣掉本体(以及 [need material] 材料),把开出的
						//     物品写进存档,再补一份权威背包快照让客户端看到结果。
						// 排布与教学会话里的既有一致:16 字节(格号 u16、模板号 u32 在 [7..11],
						// 第 2 与第 15 字节必须为 0)。
						if len(plain) < 2 {
							event(map[string]any{"kind": "consumable_rejected", "error": "missing consumable slot"})
							continue
						}
						slot := binary.LittleEndian.Uint16(plain)
						template := uint32(0)
						if len(plain) == 16 && plain[2] == 0 && plain[15] == 0 {
							template = binary.LittleEndian.Uint32(plain[7:])
						}
						def, known := catalogItem(template)
						if len(plain) != 16 || plain[2] != 0 || plain[15] != 0 {
							event(map[string]any{"kind": "consumable_rejected", "error": "unexpected consumable envelope", "request_hex": fmt.Sprintf("%x", plain)})
							continue
						}
						if !known || !def.Stackable {
							event(map[string]any{"kind": "consumable_rejected", "error": fmt.Sprintf("item %d is not a sourced consumable", template), "request_hex": fmt.Sprintf("%x", plain)})
							if !rejectItem(44, shopMedicineRefusal44(plain), "缺少该道具的使用资料，未消耗道具。") {
								return
							}
							continue
						}
						if def.Kind == usableCeraPackage || roadPackage(road, template) || road != nil && template == catalog.RoadReturnCoupon {
							used, granted, err := openFixedPackage(slot, template)
							if err != nil {
								event(map[string]any{"kind": "package_rejected", "template": template, "error": err.Error()})
								if !rejectItem(44, shopMedicineRefusal44(plain), itemUseRefusal(err, itemNames)) {
									return
								}
								continue
							}
							items, err := store.Items(context.Background(), selected.ID)
							gold, goldErr := store.Gold(context.Background(), selected.ID)
							if err != nil || goldErr != nil {
								event(map[string]any{"kind": "package_snapshot_error", "template": template})
								return
							}
							// A nested box can occupy the just-consumed parent slot.
							row := gamewire.EmptyItemRecord(used.Slot)
							if actual, ok := findSlotItem(items, 0, used.Slot); ok {
								row = gamewire.StoredItemRecord(actual)
							}
							if send(1, 44, append([]byte{1}, plain[:11]...)) != nil ||
								send(0, 14, gamewire.ItemList(0, []gamewire.ItemRecord{row}, false)) != nil ||
								send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
								return
							}
							if grantedContract(store, granted) && sendShopContracts(store, selected.ID, send) != nil {
								return
							}
							if roadPackage(road, template) && template >= 490044358 && template <= 490044361 {
								pets, petErr := creatureSnapshot(items)
								if petErr != nil || !sendRaid(pets) {
									return
								}
							}
							event(map[string]any{"kind": "package_opened", "template": template, "grants": len(granted), "role": selected.ID})
							continue
						}
						if upgradeTickets != nil {
							rule, matched, potionErr := upgradeTickets.UpgradePotionRule(template)
							if potionErr != nil {
								event(map[string]any{"kind": "upgrade_potion_rejected", "role": selected.ID, "slot": slot, "template": template, "error": potionErr.Error()})
								if send(1, 44, characters.Refusal()) != nil {
									return
								}
								continue
							}
							if matched {
								now := time.Now()
								rejectReason := ""
								if townSession == nil {
									rejectReason = "upgrade potion can only be used in town"
								}
								job := ""
								if prof, profErr := starter.Profession(selected.Profession); profErr == nil {
									job = prof.Job
								}
								var src characters.Item
								if rejectReason == "" {
									itemsNow, itemErr := store.Items(context.Background(), selected.ID)
									if itemErr != nil {
										event(map[string]any{"kind": "upgrade_potion_rejected", "role": selected.ID, "slot": slot, "template": template, "error": itemErr.Error()})
										if send(1, 44, characters.Refusal()) != nil {
											return
										}
										continue
									}
									found := false
									src, found = findSlotItem(itemsNow, 0, slot)
									if !found || src.ID != 0 || src.Template != template || src.Quantity == 0 {
										rejectReason = fmt.Sprintf("upgrade potion missing at slot %d", slot)
									} else if err := upgradeTickets.CheckUpgradePotionEligibility(rule, int(selected.Level), job, src.Quantity, upgradeTicketVirtualStackState(src), now); err != nil {
										rejectReason = err.Error()
									}
								}
								if rejectReason != "" {
									event(map[string]any{"kind": "upgrade_potion_rejected", "role": selected.ID, "slot": slot, "template": template, "mode": rule.Mode, "error": rejectReason})
									if send(1, 44, characters.Refusal()) != nil {
										return
									}
									continue
								}
								used, useErr := store.UseUpgradePotion(context.Background(), characters.UpgradePotionUse{
									Role: selected.ID, Slot: slot, Template: template, Mode: byte(rule.Mode),
									Group: rule.Group, Bonus: rule.Bonus, DurationMs: rule.DurationMs, NowMs: now.UnixMilli(),
								})
								if useErr != nil {
									event(map[string]any{"kind": "upgrade_potion_rejected", "role": selected.ID, "slot": slot, "template": template, "mode": rule.Mode, "error": useErr.Error()})
									if send(1, 44, characters.Refusal()) != nil {
										return
									}
									continue
								}
								ack := append([]byte{1}, plain[:11]...)
								row := gamewire.StoredItemRecord(used)
								if used.Quantity == 0 {
									row = gamewire.EmptyItemRecord(used.Slot)
								}
								if send(1, 44, ack) != nil ||
									send(0, 14, gamewire.ItemList(0, []gamewire.ItemRecord{row}, false)) != nil {
									return
								}
								effects, fxErr := store.UpgradePotionEffects(context.Background(), selected.ID, now.UnixMilli())
								if fxErr != nil {
									event(map[string]any{"kind": "upgrade_potion_timer_error", "role": selected.ID, "slot": slot, "template": template, "error": fxErr.Error()})
									continue
								}
								entries := make([]gamewire.UpgradePotionTimer, 0, len(effects))
								for _, eff := range effects {
									entries = append(entries, gamewire.UpgradePotionTimer{Item: eff.Item, Seconds: eff.RemainingSeconds(now.UnixMilli())})
								}
								body := gamewire.EncodeUpgradePotionTimers(entries)
								if len(body) == 0 {
									continue
								}
								if send(0, 257, body) != nil {
									return
								}
								event(map[string]any{"kind": "upgrade_potion_used", "role": selected.ID, "slot": slot, "template": template,
									"mode": rule.Mode, "group": rule.Group, "bonus": rule.Bonus, "duration_ms": rule.DurationMs,
									"until_ms": now.UnixMilli() + int64(rule.DurationMs), "remaining": used.Quantity,
									"timers_count": len(entries), "timer_body_hex": fmt.Sprintf("%x", body)})
								continue
							}
						}
						shopRow, _ := shops.ItemByTemplate(template)
						if len(shopRow.Booster) == 0 {
							// Do not consume an arbitrary special item as a health potion.
							// Its own action owner must validate and persist the effect.
							if def.Kind != "[waste]" {
								event(map[string]any{"kind": "consumable_rejected", "error": "special item action not implemented", "template": template, "item_kind": def.Kind})
								if !rejectItem(44, shopMedicineRefusal44(plain), "该道具暂不支持直接使用，未消耗道具。") {
									return
								}
								continue
							}
							// 普通消耗品
							used, err := store.ConsumeStackable(context.Background(), selected.ID, slot, template)
							if err != nil {
								event(map[string]any{"kind": "consumable_rejected", "error": err.Error(), "request_hex": fmt.Sprintf("%x", plain)})
								continue
							}
							ack := append([]byte{1}, plain[:11]...)
							row := gamewire.StoredItemRecord(used)
							if used.Quantity == 0 {
								row = gamewire.EmptyItemRecord(used.Slot)
							}
							if send(1, 44, ack) != nil ||
								send(0, 14, gamewire.ItemList(0, []gamewire.ItemRecord{row}, false)) != nil {
								return
							}
							event(map[string]any{"kind": "consumable_used", "role": selected.ID, "slot": slot, "template": template, "remaining": used.Quantity})
							continue
						}
						// 开箱:先按权重抽一条,并把它需要落位的全部信息从目录里取齐;
						// 只要有一条奖励无法解析(未取证的种类/缺格位页),整次开箱拒绝,
						// 不消耗玩家的箱子,也不放半个奖励进去。
						picked, err := rollBooster(shopRow.Booster)
						if err != nil {
							event(map[string]any{"kind": "booster_rejected", "error": err.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							continue
						}
						rewardDef, rewardKnown := catalogItem(picked.Template)
						reward := characters.BoosterReward{Template: picked.Template, Count: picked.Count, Durability: rewardDef.Durability}
						if picked.Template == 2 {
							err = fmt.Errorf("booster reward template 2 is not an item in the current PVF")
						} else if !rewardKnown {
							err = fmt.Errorf("booster reward %d is absent from the catalog", picked.Template)
						} else if rewardDef.Stackable {
							reward.Stackable = true
							reward.StackLimit = rewardDef.StackLimit
							var ok bool
							reward.SlotMin, reward.SlotMax, ok = characters.StackableSlotRange(rewardDef.Kind)
							if !ok {
								err = fmt.Errorf("booster reward %d kind %q has no sourced bag page", picked.Template, rewardDef.Kind)
							}
						}
						if err != nil {
							event(map[string]any{"kind": "booster_rejected", "error": err.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							continue
						}
						origin := fmt.Sprintf("booster:%d:%d:%d", selected.ID, template, time.Now().UnixNano())
						used, granted, err := store.UseBooster(context.Background(), characters.BoosterUse{
							Role: selected.ID, Origin: origin, Slot: slot, Template: template,
							Material: shopRow.NeedMaterial, MaterialCount: shopRow.NeedMaterialCount,
							Rewards: []characters.BoosterReward{reward},
						})
						if err != nil {
							event(map[string]any{"kind": "booster_rejected", "error": err.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							continue
						}
						ack := append([]byte{1}, plain[:11]...)
						boxRow := gamewire.StoredItemRecord(used)
						if used.Quantity == 0 {
							boxRow = gamewire.EmptyItemRecord(used.Slot)
						}
						if send(1, 44, ack) != nil ||
							send(0, 14, gamewire.ItemList(0, []gamewire.ItemRecord{boxRow}, false)) != nil {
							return
						}
						items, itemErr := store.Items(context.Background(), selected.ID)
						if itemErr != nil {
							event(map[string]any{"kind": "booster_snapshot_error", "error": itemErr.Error()})
							continue
						}
						gold, _ := store.Gold(context.Background(), selected.ID)
						if send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
							return
						}
						event(map[string]any{"kind": "booster_used", "role": selected.ID, "slot": slot, "template": template, "material": shopRow.NeedMaterial, "material_count": shopRow.NeedMaterialCount, "reward_template": picked.Template, "reward_count": picked.Count, "reward_slot": granted[0].Slot, "remaining": used.Quantity})
						continue
					}
					if cn56 && selected != nil && frame.Kind == 1 && (frame.ID == 95 || frame.ID == 96) {
						// A mailbox opened in a live dungeon must never collect ground
						// objects which can still be picked up by this session.
						if frame.ID == 96 && (tutorialSession == nil || !tutorialSession.Active) {
							recoverCNMail(selected.ID)
						}
						packets, mailErr := mailboxCNPackets(context.Background(), store, *selected, frame.ID, plain)
						if mailErr != nil {
							event(map[string]any{"kind": "mail_request_rejected", "role": selected.ID, "command": frame.ID, "error": mailErr.Error()})
							if len(packets) == 0 {
								failure := make([]byte, 8)
								failure[1] = 19
								if send(1, frame.ID, failure) != nil {
									return
								}
							}
						}
						for _, p := range packets {
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
							if p.ID == 99 && len(p.Body) >= 2 {
								mailAlarmRole, mailAlarmCount = selected.ID, int(binary.LittleEndian.Uint16(p.Body))
							}
							event(map[string]any{"kind": p.Name, "role": selected.ID, "command": p.ID, "plain_bytes": len(p.Body)})
						}
						continue
					}
					if selected != nil && frame.Kind == 1 && *clientBuild == "55.9.19.0" && (frame.ID == 94 || frame.ID == 95 || frame.ID == 96 || frame.ID == 134 || frame.ID == 315 || frame.ID == 324) {
						packets, mailErr := mailboxPackets(context.Background(), store, *selected, frame.ID, plain, fmt.Sprintf("%s:%d", base, i))
						if mailErr != nil {
							event(map[string]any{"kind": "mail_request_rejected", "role": selected.ID, "command": frame.ID, "error": mailErr.Error()})
							if send(1, frame.ID, []byte{0, 1, 0}) != nil {
								return
							}
						} else {
							for _, p := range packets {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
								event(map[string]any{"kind": p.Name, "role": selected.ID, "command": p.ID, "plain_bytes": len(p.Body)})
							}
						}
						continue
					}
					// Current 56.7.15 captured C81 ordinary/fixed quality transactions.
					if login567 && selected != nil && frame.ID == 81 && frame.Kind == 1 {
						packets, qualityErr := processEquipmentQuality567(context.Background(), store, *selected, pvfEquipment, upgradeTickets, plain, binary.LittleEndian.Uint16(frame.Raw[11:13]), medicineTown() && raid.roster.Key == 0)
						if qualityErr != nil {
							event(map[string]any{"kind": "equipment_quality_rejected", "role": selected.ID, "request_hex": hex.EncodeToString(plain), "error": qualityErr.Error()})
							if send(1, 81, gamewire.EquipmentQualityFailure81(19)) != nil {
								return
							}
							if qualityErr == errAlreadySuperior567 {
								if notice, e := gamewire.SystemNotice(uint16(selected.ID), qualityErr.Error()); e == nil && send(0, 12, notice) != nil {
									return
								}
							}
						} else {
							for _, p := range packets {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
								event(map[string]any{"kind": p.Name, "role": selected.ID, "command": p.ID, "plain_bytes": len(p.Body)})
							}
							event(map[string]any{"kind": "equipment_quality_saved", "role": selected.ID, "request_hex": hex.EncodeToString(plain)})
							if plain[6] == 3 { // C81 validated a worn equipment target.
								latest, e := store.Items(context.Background(), selected.ID)
								if e != nil || !refreshActorDetail("equipment_quality", latest, selected.ID, true) {
									return
								}
							}
						}
						continue
					}
					if selected != nil && frame.ID == 160 && frame.Kind == 1 {
						// CMD160 ENUM_CMDPACKET_USE_BOOSTER_ITEM:开箱道具的专用使用命令
						// (2026-09-16 实测:在背包里双击 [booster] 箱子,客户端显示冷却
						// 但只发这条包;服务端此前完全没有分支,所以箱子既不消耗也没奖励)。
						// 请求实测 8 字节:`u16 格号 + u8 1 + 4 字节 0`。
						var box characters.Item
						var granted []characters.BoosterGranted
						slot, batch, err := gamewire.DecodeWeightedBooster(plain)
						if login567 && len(plain) == 8 {
							slot, batch, err = gamewire.DecodeWeightedBooster567(plain)
						}
						var permits []characters.BoosterBatch567
						var replayed bool
						var held uint32
						selection := len(plain) > 8
						requestKey := fmt.Sprintf("%s-c160-%d", base, binary.LittleEndian.Uint16(frame.Raw[11:13]))
						if selection && len(plain) >= 8 {
							slot = binary.LittleEndian.Uint16(plain)
							batch = 1
							err = nil
						}
						var template uint32
						if login567 && !selection && err == nil {
							// Same authenticated connection and frame sequence replay must
							// be resolved before the consumed source slot is looked up.
							box, granted, replayed, err = store.BoosterReplay567(context.Background(), selected.ID, requestKey, slot, batch)
							if replayed {
								template = box.Template
							}
						}
						if err == nil && !replayed {
							items, listErr := store.Items(context.Background(), selected.ID)
							if listErr != nil {
								err = listErr
							} else {
								for _, row := range items {
									if row.Space == 0 && row.Slot == slot {
										template = row.Template
										held = row.Quantity
									}
								}
								if template == 0 {
									err = fmt.Errorf("slot %d holds no stored item", slot)
								}
							}
						}
						if login567 && !selection && !replayed && err == nil {
							if batch > 1 && held < batch {
								err = fmt.Errorf("empty booster stack")
							} else if upgradeTickets != nil {
								def, known := upgradeTickets.StackableDef(template)
								if !known {
									if batch > 1 {
										err = fmt.Errorf("booster batch source unavailable")
									}
								} else {
									limit, limitErr := catalog.BoosterBatchLimit567(def)
									if limitErr != nil {
										if batch > 1 {
											err = limitErr
										}
									} else if limit == 1 && batch != 1 {
										err = fmt.Errorf("booster opens one at a time by source")
									} else {
										p := characters.BoosterBatch567{Template: template, Total: batch, Limit: limit, Key: requestKey}
										if !p.ValidFor(template, batch) {
											err = fmt.Errorf("invalid native booster batch permit")
										} else {
											permits = []characters.BoosterBatch567{p}
											event(map[string]any{"kind": "booster_batch_plan_567", "role": selected.ID, "template": template, "requested": batch, "source_limit": limit, "chunks": p.Chunks()})
										}
									}
								}
							} else if batch > 1 {
								err = fmt.Errorf("booster batch source unavailable")
							}
						}
						row, known := shops.ItemByTemplate(template)
						if *boxPath != "" {
							row, known = boxRules.Boxes[template]
						}
						if err == nil && (questSession == nil || questSession.Role.ID != selected.ID) {
							err = fmt.Errorf("box requires an active role")
						}
						if err == nil && !replayed {
							def, ok := catalogItem(template)
							// Some inventory indexes keep only a summary. Multi-choice
							// dispatch requires the original category and reward rows.
							if selection && upgradeTickets != nil {
								if script, found := upgradeTickets.StackableDef(template); found {
									def, ok = script, true
								}
							}
							if store.DevilItem(template) {
								if batch != 1 || selection || !medicineTown() {
									err = fmt.Errorf("devil item requires a single town use")
								} else {
									box, err = store.UseDevilItem(context.Background(), selected.ID, slot, template)
								}
							} else if skyRules567 != nil && template == 10407640 {
								if selection || !medicineTown() {
									err = fmt.Errorf("sky box needs town")
								} else {
									box, granted, err = store.SkyOpenRewardBox567(context.Background(), selected.ID, skyRules567, slot, batch, fmt.Sprintf("%s-sky-box-%d", base, binary.LittleEndian.Uint16(frame.Raw[11:13])), permits...)
								}
							} else if login567 && template == 10429026 {
								if engravedRules567 == nil || !medicineTown() || !selection {
									err = fmt.Errorf("engraved box requires verified source and town selection")
								} else {
									box, granted, err = openEngravedRewardBox567(store, questSession.Role, plain, engravedRules567)
								}
							} else if eventExchangeRules != nil && (template == 490043850 || template == 490043858 || template == 490044461) {
								if !medicineTown() || !eventExchangeRules.Ready(template) {
									err = fmt.Errorf("event box requires town and validated contents")
								} else {
									box, granted, err = openEventExchangeBoxWire567(store, questSession.Role, eventExchangeRules, template, plain, fmt.Sprintf("%s-event-box-%d", base, binary.LittleEndian.Uint16(frame.Raw[11:13])), permits...)
								}
							} else if eventExchangeRules != nil && eventExchangeRules.IsProduct(template) {
								err = fmt.Errorf("item requires its native action")
							} else if login567 && template == catalog.DelezieMaterialBox567 {
								if selection || !medicineTown() {
									err = fmt.Errorf("Delezie material box requires town")
								} else {
									box, granted, err = store.OpenDelezieMaterialBox567(context.Background(), selected.ID, upgradeTickets, slot, batch, fmt.Sprintf("%s-%d", base, binary.LittleEndian.Uint16(frame.Raw[11:13])), permits...)
								}
							} else if login567 && odysseyBox(template) {
								box, granted, err = openOdysseyBox(store, questSession.Role, template, plain, upgradeTickets, pvfEquipment, medicineTown(), permits...)
							} else if orderLoot != nil && orderLoot.OmenCoupon(template) {
								if selection || !medicineTown() {
									err = fmt.Errorf("omen coupon requires town")
								} else {
									box, granted, err = openOrderOmenCoupon(orderLoot, store, selected.ID, slot, template, batch, catalogItem, permits...)
								}
							} else if worldBossRules != nil && worldBossRules.IsPrizeBox(template) {
								if selection || !medicineTown() {
									err = fmt.Errorf("world boss prize requires town")
								} else {
									box, granted, err = openWorldBossPrize(worldBossRules, store, selected.ID, slot, template, batch, permits...)
								}
							} else if passBoosters.hasBox(template) {
								if selection || !medicineTown() {
									err = fmt.Errorf("pass box requires town")
								} else {
									box, granted, err = passBoosters.open(store, questSession.Role, slot, template, batch, permits...)
								}
							} else if season567.hasSelection(template) {
								if !medicineTown() || !selection {
									err = fmt.Errorf("season selector requires town")
								} else {
									box, granted, err = season567.openSelection(store, questSession.Role, template, plain, pvfEquipment)
								}
							} else if season567.hasBox(template) {
								if !medicineTown() || selection {
									err = fmt.Errorf("season box requires town")
								} else {
									box, granted, err = season567.open(store, questSession.Role, slot, template, batch, permits...)
								}
							} else if cn567 && (cloneBoxes567[template] != nil || template == 490720446) {
								if !medicineTown() || selection != (cloneBoxes567[template] != nil) {
									err = fmt.Errorf("invalid town box use")
								} else if selection {
									box, granted, err = openAvatarBox(store, questSession.Role, template, plain, avatarBoxes)
								} else {
									box, granted, err = openStarBox567(store, questSession.Role, slot, batch, upgradeTickets, permits...)
								}
							} else if historyBoosters[template] != nil {
								if selection || !medicineTown() {
									err = fmt.Errorf("historical booster requires town")
								} else {
									box, granted, err = historyBoosters.open(store, questSession.Role, slot, template, batch, raid.roster.Key != 0, permits...)
								}
							} else if historyChoices != nil && historyChoices.items[template].ID != 0 && template != 0 {
								if !selection || !medicineTown() {
									err = fmt.Errorf("historical selector requires town")
								} else {
									box, granted, err = historyChoices.open(store, questSession.Role, template, plain)
								}
							} else if roadPackage(road, template) || ok && def.Kind == usableCeraPackage {
								if selection || batch != 1 {
									err = fmt.Errorf("open one fixed package at a time")
								} else if roadPackage(road, template) && (!medicineTown() || raid.roster.Key != 0 && selectionExcludesRaid(def.Source)) {
									err = fmt.Errorf("road package requires town")
								} else {
									box, granted, err = openFixedPackage(slot, template)
								}
							} else if selection && (cn567 && isSelection567(template) || roadSelection(road, template) || isSingleSelection(plain, def, ok)) {
								if !permanentItems || townSession == nil || normalGate || selectorReturnPending || landingPending ||
									nextDungeon != nil || len(deferredBirth) != 0 || (tutorialSession != nil && tutorialSession.Active) || (raid.roster.Key != 0 && selectionExcludesRaid(def.Source)) {
									err = fmt.Errorf("selection requires permanent items and town inventory")
								} else if cn567 && isAvatar567(template) {
									box, granted, err = openAvatar567(store, questSession.Role, template, plain, avatarBoxes)
								} else if cn567 && isOrb567(template) {
									box, granted, err = openOrb567(store, questSession.Role, plain, def, upgradeTickets)
								} else if cn567 && isSelection567(template) {
									box, granted, err = openSelection567(store, questSession.Role, plain, def, upgradeTickets, pvfEquipment, miracleVillage(townSession))
								} else if roadSelection(road, template) {
									box, granted, err = openRoadSelection(road, store, questSession.Role, template, plain)
								} else if activities != nil && template == carnivalChangeBox {
									box, granted, err = openCarnivalChange(store, questSession.Role, plain, upgradeTickets)
								} else if activities != nil && template == 490044386 {
									box, granted, err = openCarnivalPet(store, questSession.Role, plain, def, itemNames, pvfEquipment)
								} else {
									box, granted, err = openSingleSelection(store, questSession.Role, template, plain, itemNames, upgradeTickets, pvfEquipment, activities != nil, miracleVillage(townSession))
								}
							} else if !selection && activities != nil && activities.boxes[template].ID != 0 {
								if townSession == nil || normalGate || selectorReturnPending || landingPending || nextDungeon != nil || len(deferredBirth) != 0 || tutorialSession != nil && tutorialSession.Active {
									err = fmt.Errorf("activity box requires town")
								} else {
									box, granted, err = openActivityBox(store, questSession.Role, slot, batch, activities.boxes[template], upgradeTickets, permits...)
								}
							} else if !selection && permanentItems && storeBooster(template) {
								dungeon := tutorialSession != nil && tutorialSession.Active
								if raid.roster.Key != 0 && storeBoosterExcludesRaid(template) || dungeon && (!storeBoosterAllowsDungeon(template) || !tutorialSession.Loaded || tutorialSession.PlayerDead()) ||
									!dungeon && (townSession == nil || normalGate || selectorReturnPending || landingPending || nextDungeon != nil || len(deferredBirth) != 0) {
									err = fmt.Errorf("selection requires permanent items and town inventory")
								} else {
									box, granted, err = openStoreBooster(store, questSession.Role, slot, template, batch, upgradeTickets, permits...)
								}
							} else if !known && !selection {
								err = fmt.Errorf("item %d is absent from the catalog", template)
							} else if selection {
								box, granted, err = openAvatarBox(store, questSession.Role, template, plain, avatarBoxes)
							} else if int32(questSession.Role.Level) < row.MinimumLevel {
								err = fmt.Errorf("box minimum level not reached")
							} else {
								box, granted, err = openBoosterBatch(store, selected.ID, slot, template, row, catalogItem, batch, permits...)
							}
						}
						if err != nil {
							event(map[string]any{"kind": "booster_rejected", "role": selected.ID, "slot": slot, "template": template, "error": err.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							// 失败也要回包:客户端在等应答,不回包它会一直挂在开箱动作上。
							if send(1, 160, characters.Refusal()) != nil {
								return
							}
							message := itemUseRefusal(err, itemNames)
							notice, noticeErr := gamewire.SystemNotice(uint16(selected.ID), message)
							if noticeErr != nil {
								event(map[string]any{"kind": "item_use_notice_error", "error": noticeErr.Error()})
							} else {
								if send(0, 12, notice) != nil {
									return
								}
								event(map[string]any{"kind": "item_use_failure_notice", "role": selected.ID, "message": message})
							}
							continue
						}
						// 应答里的"使用物"(模板号 + 格号)必须是刚被消耗的那个箱子:
						// 客户端拿它跟自己记着的开箱目标比对,对不上就跳过清格与刷新。
						displayGrants := granted
						if login567 && !selection && batch > 1 {
							var displayErr error
							displayGrants, displayErr = aggregateBoosterDisplay567(granted)
							if displayErr != nil {
								event(map[string]any{"kind": "booster_result_projection_error", "role": selected.ID, "error": displayErr.Error()})
								return
							}
						}
						if send(1, 160, gamewire.UsedBooster(slot, template, displayGrants)) != nil {
							return
						}
						items, itemErr := store.Items(context.Background(), selected.ID)
						if itemErr != nil {
							event(map[string]any{"kind": "booster_snapshot_error", "error": itemErr.Error()})
							continue
						}
						// A selection reward may immediately reuse its consumed box slot.
						boxRow := gamewire.EmptyItemRecord(box.Slot)
						if actual, ok := findSlotItem(items, 0, box.Slot); ok {
							boxRow = gamewire.StoredItemRecord(actual)
						}
						if send(0, 14, gamewire.ItemList(0, []gamewire.ItemRecord{boxRow}, false)) != nil {
							return
						}
						gold, _ := store.Gold(context.Background(), selected.ID)
						if send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
							return
						}
						if login567 {
							if err := refreshMaterials(); err != nil {
								return
							}
							if eventInventoryActive {
								rows, rev, eventErr := store.EventAccountInventory567(context.Background(), selected.ID)
								if eventErr != nil {
									return
								}
								payload, eventErr := eventInventorySnapshot567(rows)
								if eventErr != nil || send(0, 13, payload) != nil {
									return
								}
								eventInvRole, eventInvRevision = selected.ID, rev
							}
						}
						if store.DevilItem(template) && !devil.refresh(selected.ID, true) {
							return
						}
						refreshAvatar, refreshPet := selection || season567.hasAvatarRewards(template), passBoosters.isCreature(template) || road != nil && (template == 490044347 || template == 490044362 || template >= 490044358 && template <= 490044361)
						for _, grant := range granted {
							if !cn567 {
								break
							}
							if it, ok := findSlotItem(items, 1, grant.Slot); ok && it.Template == grant.Template {
								refreshAvatar = true
							}
							if it, ok := findSlotItem(items, characters.CreatureSpace, grant.Slot); ok && it.Template == grant.Template {
								refreshPet = true
							}
						}
						if refreshAvatar {
							if send(0, 13, gamewire.AvatarInventoryList(0, spaceRowsFor(items, 1))) != nil {
								return
							}
						}
						if refreshPet || activities != nil && (template == 490044386 || template >= 490041700 && template <= 490041702) {
							pets, petErr := creatureSnapshot(items)
							if petErr != nil || !sendRaid(pets) {
								return
							}
						}
						if grantedContract(store, granted) && sendShopContracts(store, selected.ID, send) != nil {
							return
						}
						rewards := make([]map[string]any, 0, len(displayGrants))
						for _, r := range displayGrants {
							rewards = append(rewards, map[string]any{"template": r.Template, "count": r.Count, "slot": r.Slot})
						}
						event(map[string]any{"kind": "booster_used", "role": selected.ID, "slot": slot, "template": template, "rewards": rewards, "remaining": box.Quantity, "requested": batch, "replayed": replayed})
						if login567 && !syncStarShards567("booster_committed") {
							return
						}
						continue
					}
					if selected != nil && townSession != nil && frame.ID == 862 && len(deferredBirth) == 0 && (tutorialSession == nil || !tutorialSession.Active) {
						// CMD862 ENUM_CMDPACKET_SYNC_ITEM_SPACE:客户端要求服务端重发某
						// 个空间的权威内容(正文 = u8 空间号,本机 23/23 份抓包都是 0xFF =
						// "不限",见 characters.DecodeSyncItemSpace 的取证)。
						//
						// 它出现的位置很说明问题:登录后的开面板序列(63/433/67/120/707/120
						// 之后)、进城之后(CMD36 的应答后面)、进副本之后、以及
						// **MOVE_ITEMSPACE(CMD19)处理器内部**(0x1456D396A/0x1456D5223)。
						// 也就是每次客户端本地动了物品、或刚打开需要显示背包的界面,
						// 它就问一次;发送器自带 1000 毫秒限流。
						//
						// Use authoritative lists rather than a CMD862 acknowledgement,
						// which would cause the client to retry its last move.
						space, sErr := characters.DecodeSyncItemSpace(plain)
						if sErr != nil {
							event(map[string]any{"kind": "item_space_sync_rejected", "error": sErr.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							continue
						}
						snapshot, snapErr := store.Items(context.Background(), selected.ID)
						if snapErr != nil {
							event(map[string]any{"kind": "item_space_sync_failed", "error": snapErr.Error(), "space": space.Space})
							continue
						}
						gold, _ := store.Gold(context.Background(), selected.ID)
						packets := syncItemSpacePackets(space.Space, snapshot, gold, cn56)
						sent := make([]string, 0, len(packets))
						for _, p := range packets {
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
							sent = append(sent, p.Name)
						}
						event(map[string]any{"kind": "item_space_sync_sent", "role": selected.ID, "space": space.Space, "packets": sent})
						continue
					}
					if selected != nil && frame.ID == 20 && frame.Kind == 1 && (tutorialSession == nil || !tutorialSession.Active) {
						// CMD20 ENUM_CMDPACKET_SORT_ITEM: 768B plaintext =
						// u16 A + u16 380 + 380*u16 old->new permutation + 2*u16 zero.
						// Client's inbound CMD20 handler (sub_1450A7620) only decodes/logs
						// PB_ENUM_CMDPACKET_SORT_ITEM and does not refresh inventory; sorting
						// must reorder persisted stackable slots and publish NOTI13 snapshot
						// so the UI converges on stored truth.
						sortReq, decodeErr := gamewire.DecodeBagSort(plain)
						if decodeErr != nil {
							event(map[string]any{"kind": "bag_sort_rejected", "role": selected.ID,
								"error": decodeErr.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							continue
						}
						result, sortErr := store.SortStackableByPermutation(context.Background(), selected.ID, sortReq.Permutation)
						if sortErr != nil {
							event(map[string]any{"kind": "bag_sort_rejected", "role": selected.ID,
								"error": sortErr.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							continue
						}
						items, itemErr := store.Items(context.Background(), selected.ID)
						if itemErr != nil {
							event(map[string]any{"kind": "bag_sort_refresh_error", "role": selected.ID, "error": itemErr.Error()})
							continue
						}
						gold, _ := store.Gold(context.Background(), selected.ID)
						if send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
							return
						}
						event(map[string]any{"kind": "bag_sort_ok", "role": selected.ID,
							"a": sortReq.A, "count": sortReq.Count,
							"rows_moved": result.RowsMoved, "moved": result.Moved,
							"refresh": "noti13-main-inventory", "refresh_rows": len(items)})
						continue
					}
					if *oathReinforceWire == "true" && selected != nil && frame.Kind == 1 && (frame.ID == 2417 || frame.ID == 2418) {
						if townSession == nil || townSession.Transient || normalGate || selectorReturnPending || landingPending || len(deferredBirth) != 0 || nextDungeon != nil || tutorialSession != nil && tutorialSession.Active {
							p := gamewire.OathUpgradeResult567(frame.ID, false, 0, 0)
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
							continue
						}
						ack, err := oathReinforceRequest567(store, oathReinforceRules, oathRules, selected.ID, frame.ID, plain)
						if err == nil {
							if e := refreshRoleFame567(selected.ID); e != nil {
								event(map[string]any{"kind": "role_fame_snapshot_error", "role": selected.ID, "error": e.Error()})
								return
							}
						}
						if err == nil && frame.ID == 2417 {
							items, e := store.Items(context.Background(), selected.ID)
							if e != nil {
								return
							}
							gold, e := store.Gold(context.Background(), selected.ID)
							if e != nil {
								return
							}
							if send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
								return
							}
							capacity, vault, e := store.Vault(context.Background(), selected.ID)
							if e != nil {
								return
							}
							rows := make([]gamewire.ItemRecord, 0, len(vault))
							for _, i := range vault {
								rows = append(rows, gamewire.StoredItemRecord(i))
							}
							if send(0, 13, gamewire.PersonalVault(capacity, rows)) != nil {
								return
							}
							if accountVaultRules != nil {
								state, e := store.AccountVault(context.Background(), selected.ID, accountVaultRules, catalogItem)
								if e != nil {
									return
								}
								body, e := gamewire.AccountVaultBody(state)
								if e != nil || send(0, 13, body) != nil {
									return
								}
							}
						}
						if send(ack.Kind, ack.ID, ack.Body) != nil {
							return
						}
						if !sendOath(selected.ID, nil) {
							return
						}
						if err != nil {
							event(map[string]any{"kind": "oath_reinforce_error", "role": selected.ID, "command": frame.ID, "error": err.Error()})
						} else {
							if !refreshWorn("oath_reinforce_updated", map[string]any{"role": selected.ID}) {
								return
							}
						}
						continue
					}
					if oathRules != nil && selected != nil && frame.Kind == 1 && frame.ID == 2382 {
						if townSession != nil && len(deferredBirth) == 0 && (tutorialSession == nil || !tutorialSession.Active) {
							if plain == nil {
								plain = []byte{}
							}
							if !sendOath(selected.ID, plain) {
								return
							}
						}
						continue
					}
					if knightShieldRules567 != nil && selected != nil && frame.Kind == 1 && frame.ID == 649 {
						v, e := gamewire.DecodeKnightFavorites567(plain)
						if e == nil {
							v, e = store.KnightShieldChange567(context.Background(), selected.ID, knightShieldRules567, fmt.Sprintf("%s-shield-649-%d", base, binary.LittleEndian.Uint16(frame.Raw[11:13])), plain, medicineTown(), &v, nil)
						}
						if e != nil {
							if send(1, 649, gamewire.KnightShieldFailure567()) != nil {
								return
							}
						} else {
							if send(1, 649, gamewire.KnightShieldBody567(v, true)) != nil || send(0, 567, gamewire.KnightShieldBody567(v, false)) != nil {
								return
							}
						}
						continue
					}
					if selected != nil && frame.ID == 19 && (tutorialSession == nil || !tutorialSession.Active ||
						login567 && frame.Kind == 1 && tutorialSession.Loaded && tutorialSession.Role == selected.ID && dungeonAvatarMove567(plain)) {
						dungeonAvatarMove := login567 && tutorialSession != nil && tutorialSession.Active && tutorialSession.Loaded
						// CMD19 ENUM_CMDPACKET_MOVE_ITEMSPACE:背包内拖动(空间 0→0)与
						// 穿脱装备(空间 0↔3)。"整理"按钮实际发 CMD20，不走 CMD19。
						// (characters.DecodeBagMove 是同一份解析)。
						move, err := characters.DecodeBagMove(plain)
						// 每一次 CMD19 都把解出来的端点记一条:被拒的包本来就会记 request_hex,
						// 但"客户端到底点了什么"只有解码后才看得出来(2026-09-17 排查"看不出来
						// 到底点了哪里"时缺的就是这条)。纯观测,不参与判定。
						if err == nil {
							event(map[string]any{"kind": "item_move_request", "role": selected.ID,
								"from_space": move.FromSpace, "from_slot": move.FromSlot, "from_id": move.FromID,
								"amount": move.Amount, "to_space": move.ToSpace, "to_slot": move.ToSlot, "to_id": move.ToID})
						}
						switch {
						case err != nil:
						case knightShieldRules567 != nil && (move.FromSpace == 33 || move.FromSpace == 34 || move.ToSpace == 33 || move.ToSpace == 34 || knightShieldRules567.Physical() && selected.Profession == 12 && ((move.FromSpace == 3 && move.FromSlot == 24) || (move.ToSpace == 3 && move.ToSlot == 24))):
							v, e := store.KnightShieldChange567(context.Background(), selected.ID, knightShieldRules567, fmt.Sprintf("%s-shield-19-%d", base, binary.LittleEndian.Uint16(frame.Raw[11:13])), plain, medicineTown(), nil, &move)
							if e != nil {
								err = e
								break
							}
							if send(0, 567, gamewire.KnightShieldBody567(v, false)) != nil || send(1, 19, gamewire.KnightShieldMoveAck567(move)) != nil {
								return
							}
							if knightShieldRules567.Physical() {
								items, e := store.Items(context.Background(), selected.ID)
								if e != nil {
									return
								}
								appearance, e := gamewire.UserInfoBasic565WithEquipment(uint16(selected.ID), selected.Name, selected.Profession, selected.PackedGrowth(), selected.Level, validatedMigratedLooks(items))
								if e != nil || send(0, 2, appearance) != nil || !refreshActorDetail("knight_shield_physical", items, selected.ID, true) {
									return
								}
							}
							continue
						case characters.CreatureAddress(move.FromSpace, move.FromSlot) || characters.CreatureAddress(move.ToSpace, move.ToSlot):
							if !cn56 || frame.Kind != 1 || townSession == nil || len(deferredBirth) != 0 {
								err = fmt.Errorf("creature movement requires a ready town actor")
								break
							}
							var packets []gamewire.RaidPacket
							var fame uint32
							var committed bool
							var moveErr error
							if *nativePet567 == "true" && move.FromSpace == 7 && move.ToSpace == 3 && move.ToSlot == 26 && characters.PetEgg567(move.FromID) {
								key := fmt.Sprintf("pet567:%s:19:%d", base, binary.LittleEndian.Uint16(frame.Raw[11:13]))
								packets, fame, committed, moveErr = hatchEquipCreature567(store, *selected, move, actorDetailEntryBody, currentSkillTrees, key, plain)
							} else {
								packets, fame, committed, moveErr = moveCreatureCN(store, *selected, move, actorDetailEntryBody, currentSkillTrees)
							}
							if moveErr != nil {
								if committed {
									event(map[string]any{"kind": "creature_refresh_error", "role": selected.ID, "error": moveErr.Error()})
									return
								}
								err = moveErr
								break
							}
							if !sendRaid(packets) {
								return
							}
							selected.Fame = fame
							if townSession.Role.ID == selected.ID {
								townSession.Role.Fame = fame
							}
							if questSession != nil && questSession.Role.ID == selected.ID {
								questSession.Role.Fame = fame
							}
							if move.FromSpace == 3 || move.ToSpace == 3 {
								actorDetailRefreshed = true
							}
							event(map[string]any{"kind": "creature_move_ack", "role": selected.ID, "from_space": move.FromSpace, "from": move.FromSlot, "to_space": move.ToSpace, "to": move.ToSlot, "fame": fame})
							continue
						case store.OddInventoryEnabled() && (move.FromSpace == 47 || move.ToSpace == 47):
							if frame.Kind != 1 || townSession == nil || len(deferredBirth) != 0 {
								err = fmt.Errorf("odd movement requires ready town actor")
								break
							}
							var refreshOdd func([]characters.Item) (entryPacket, error)
							if move.FromSlot >= 200 || move.ToSlot >= 200 {
								xp, xpErr := store.TotalExperience(context.Background(), selected.ID)
								if xpErr != nil {
									err = xpErr
									break
								}
								refreshOdd = func(items []characters.Item) (entryPacket, error) {
									body, e := equipmentDetailBody(actorDetailEntryBody, selected.ID, items, currentSkillTrees, xp)
									return entryPacket{"odd_actor_detail_refreshed", 0, 2, body}, e
								}
							}
							packets, moveErr := moveOddInventory567(store, selected.ID, move, refreshOdd)
							if moveErr != nil {
								err = moveErr
								break
							}
							for _, p := range packets {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
							}
							event(map[string]any{"kind": "odd_move_committed", "role": selected.ID, "from": move.FromSlot, "to": move.ToSlot})
							continue
						case move.FromSpace == 0 && move.ToSpace == 0:
							result, moveErr := store.MoveBagSlotsWith(context.Background(), selected.ID, move.FromSlot, move.ToSlot, move.FromID, move.ToID, move.Amount, catalogItem)
							if moveErr != nil {
								err = moveErr
								break
							}
							ack := gamewire.ItemMoveAck(0, move.FromSlot, 0, move.ToSlot)
							// ack 里的数量是提交后的实际叠数;回 0 会让客户端退回
							// "1 个"的显示(教学会话里的同一条注释)。
							binary.LittleEndian.PutUint32(ack[4:], result.Amount)
							if send(1, 19, ack) != nil {
								return
							}
							event(map[string]any{"kind": "bag_move_ack", "role": selected.ID, "from": move.FromSlot, "to": move.ToSlot, "amount": result.Amount})
							continue
						case (move.FromSpace == 0 && move.ToSpace == 3) || (move.FromSpace == 3 && move.ToSpace == 0) ||
							(cn56 && move.FromSpace == 3 && move.ToSpace == 3 && catalog.IsOathSlot(move.FromSlot) && catalog.IsOathSlot(move.ToSlot)):
							from, to := move.FromSpace, move.ToSpace
							src, dst := move.FromSlot, move.ToSlot
							id, destinationID := move.FromID, move.ToID
							// 实测右键脱下把空背包格放在前面、已穿戴物品放在后面,
							// 这里统一成"从装备到背包",应答顺序保持原样。判定收在
							// normalizeMoveEndpoints 里(时装那条 1↔3 用的是同一份)。
							if normalized, ok := normalizeMoveEndpoints(move); ok {
								from, to = normalized.FromSpace, normalized.ToSpace
								src, dst = normalized.FromSlot, normalized.ToSlot
								id, destinationID = normalized.FromID, normalized.ToID
							}
							wearing := from == 0 && to == 3 && src >= 9 && src <= 64
							removing := from == 3 && to == 0 && dst >= 9 && dst <= 64
							oathMove := cn56 && (from == 3 && catalog.IsOathSlot(src) || to == 3 && catalog.IsOathSlot(dst))
							if !wearing && !removing && !(oathMove && from == 3 && to == 3) {
								err = fmt.Errorf("unsupported equipment move direction")
								break
							}
							if move.Amount > 1 {
								err = fmt.Errorf("equipment moves carry one unit")
								break
							}
							var view equipmentMoveView
							var xp uint64
							var goldNow uint32
							if gamewire.IsEntry565ActorDetail(actorDetailEntryBody) {
								xp, err = store.TotalExperience(context.Background(), selected.ID)
								if err != nil {
									break
								}
								goldNow, err = store.Gold(context.Background(), selected.ID)
								if err != nil {
									break
								}
							}
							preview := view.prepare(src, dst, *selected, actorDetailEntryBody, currentSkillTrees, xp)
							var swapErr error
							if oathMove {
								_, swapErr = store.SwapOathEquipment(context.Background(), selected.ID, from, src, to, dst, uint32(id), uint32(destinationID), pvfEquipment.Item, preview)
							} else {
								item, ok := catalogItem(uint32(id))
								if !ok {
									err = fmt.Errorf("equipment absent from source catalog")
									break
								}
								if fitErr := checkEquipmentSlotFit(item, wearing, src, dst); fitErr != nil {
									err = fitErr
									break
								}
								if destinationID != 0 {
									destination, ok := catalogItem(uint32(destinationID))
									if !ok || destination.Stackable {
										err = fmt.Errorf("destination equipment absent from source catalog")
										break
									}
									destinationBody, known := characters.BodySlots[destination.Kind]
									if !known || wearing && destinationBody != dst || removing && destinationBody != src {
										err = fmt.Errorf("destination item does not fit exchanged body slot")
										break
									}
								}
								// The client may still believe a target slot is empty and send
								// destinationID=0. SwapEquipmentSlots intentionally accepts that
								// blind endpoint for the same-body drag path, so the server must
								// itself verify what the store actually holds at the destination.
								// Otherwise a necklace sitting in bag slot 9 got exchanged into
								// weapon slot 12 when a sword was dragged out, and the sword could
								// no longer be equipped back. Check the held item's real body part
								// whenever the client reports no destination identity.
								if destinationID == 0 {
									stored, listErr := store.Items(context.Background(), selected.ID)
									if listErr != nil {
										err = listErr
										break
									}
									expectedBody := dst
									if removing {
										expectedBody = src
									}
									for _, held := range stored {
										if held.Space != to || held.Slot != dst {
											continue
										}
										heldDef, known := catalogItem(held.Template)
										heldBody, bodyKnown := characters.BodySlots[heldDef.Kind]
										if !known || heldDef.Stackable || !bodyKnown || heldBody != expectedBody {
											if known {
												err = fmt.Errorf("occupied destination slot holds %s (template %d), which does not fit body slot %d", heldDef.Kind, held.Template, expectedBody)
											} else {
												err = fmt.Errorf("occupied destination slot holds uncatalogued template %d", held.Template)
											}
										}
										break
									}
								}
								if err != nil {
									break
								}
								swap := store.SwapEquipmentSlots
								if cn56 {
									swap = store.SwapEquipmentSlotsCN
								}
								_, swapErr = swap(context.Background(), selected.ID, from, src, to, dst, uint32(id), uint32(destinationID), preview)
							}
							if swapErr != nil {
								err = swapErr
								break
							}
							latest := view.items
							selected.Fame, _ = wornFameForRole567(selected.ID, latest, selected.Level)
							if townSession != nil && townSession.Role.ID == selected.ID {
								townSession.Role.Fame = selected.Fame
							}
							if questSession != nil && questSession.Role.ID == selected.ID {
								questSession.Role.Fame = selected.Fame
							}
							if send(1, 19, gamewire.ItemMoveAck(move.FromSpace, move.FromSlot, move.ToSpace, move.ToSlot)) != nil ||
								send(0, 14, gamewire.ItemList(from, []gamewire.ItemRecord{view.source}, false)) != nil ||
								send(0, 14, gamewire.ItemList(to, []gamewire.ItemRecord{view.destination}, false)) != nil {
								return
							}
							event(map[string]any{"kind": "equipment_move_ack", "role": selected.ID, "from_space": from, "from": src, "to_space": to, "to": dst, "template": id, "destination": destinationID})
							if len(view.frames) != 0 {
								for _, p := range view.frames {
									if send(p.Kind, p.ID, p.Body) != nil {
										return
									}
									event(map[string]any{"kind": p.Name, "role": selected.ID, "reason": "equipment_move_committed", "template": id, "plain_bytes": len(p.Body)})
								}
								actorDetailRefreshed = true
								if send(0, 13, gamewire.MainInventorySnapshot(latest, goldNow)) != nil {
									return
								}
								event(map[string]any{"kind": "equipment_appearance_refreshed", "role": selected.ID, "template": id, "worn_rows": len(spaceRowsFor(latest, 3)), "reason": "equipment_move_committed"})
							}
							if oathMove && (from == 3 && src == 49 || to == 3 && dst == 49) && !sendOath(selected.ID, nil) {
								return
							}
							if armory != nil && (from == 3 || to == 3) && !sendArmory(selected.ID, latest) {
								return
							}
							continue
						case (move.FromSpace == 1 && move.ToSpace == 3) || (move.FromSpace == 3 && move.ToSpace == 1):
							// **穿/脱时装**:此前这条落进 default(拒绝),用户实测"装扮栏有了但无法装备"。
							// 时装存在空间 1、穿在身上是空间 3 的时装配件位,`SwapEquipmentSlots`
							// 本身就接受任意 from/to 空间,所以直接复用,格位用客户端给的
							// (拖动已经把它放到目标格)。
							// 判定用**客户端自己的那张类型表**(`avatarTypeRow` → 精确 12 个
							// 时装部件名,见 itemclass.go),不用 `strings.Contains(kind,"avatar")`
							// —— 后者会把商城礼券 `[avatar gift]` 也当穿戴物放行(它是 1 件
							// 可堆叠礼券,`[定义+0x848]` 不在 0..11)。
							// 参考实现(115-main)同一语义:那边用 `strings.HasSuffix(kind," avatar]")`。
							//
							// **端点归一**(2026-09-17 实测两次):脱下时客户端把**空的那一头放在前面**
							// —— `from_space=1 from_slot=0 from_id=0 → to_space=3 to_slot=8 to_id=412580072`
							// (23:58:02 与 23:58:03 两条,当时被我们以 `kind ""` 拒掉,用户看到的就是
							// "穿上去了但脱不下来")。上面 0↔3 那条用的是同一份归一。
							normalized, ok := normalizeMoveEndpoints(move)
							if move.AppearanceFlag == 1 {
								normalized, ok = move, true
							}
							if !ok {
								err = fmt.Errorf("space 1/3 move names no item")
								break
							}
							if move.AppearanceFlag == 0 && (!avatarTypeRow(normalized.FromID) || (normalized.ToID != 0 && !avatarTypeRow(normalized.ToID))) {
								err = fmt.Errorf("space 1/3 move names non-avatar")
								break
							}
							view, wearErr := moveAvatarWithPreview(store, *selected, normalized, actorDetailEntryBody, currentSkillTrees, login567)
							if wearErr != nil {
								err = wearErr
								break
							}
							if login567 {
								artifactSession.syncOutfit(pvfEquipment, *selected, view.items)
							}
							selected.Fame, _ = wornFameForRole567(selected.ID, view.items, selected.Level)
							if townSession != nil && townSession.Role.ID == selected.ID {
								townSession.Role.Fame = selected.Fame
							}
							if questSession != nil && questSession.Role.ID == selected.ID {
								questSession.Role.Fame = selected.Fame
							}
							ack := gamewire.ItemMoveAck(move.FromSpace, move.FromSlot, move.ToSpace, move.ToSlot)
							if view.appearanceOnly {
								ack[len(ack)-1] = move.AppearanceFlag
							}
							if send(1, 19, ack) != nil {
								return
							}
							frames := view.frames
							if dungeonAvatarMove {
								frames = dungeonAvatarMoveFrames567(frames)
							}
							for _, p := range frames {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
								event(map[string]any{"kind": p.Name, "role": selected.ID, "reason": "avatar_move_committed", "plain_bytes": len(p.Body)})
							}
							if dungeonAvatarMove {
								if !refreshDungeonVisual567("avatar_move_committed", true) {
									return
								}
								state := orderActor(uint16(selected.ID), 1)
								if send(state.Kind, state.ID, state.Body) != nil || !reapplyWeaponSkin567("avatar_move_committed") {
									return
								}
							}
							if len(view.frames) > 2 {
								actorDetailRefreshed = true
							}
							event(map[string]any{"kind": "avatar_equip_ack", "role": selected.ID, "from_space": move.FromSpace, "from": move.FromSlot, "to_space": move.ToSpace, "to": move.ToSlot, "template": move.FromID})
							continue
						case move.FromSpace == 1 && move.ToSpace == 1:
							// **装扮栏内部换位(拖动 / 整理)**:此前这条落进 default,回
							// `unsupported item move spaces 1->1`。2026-09-17 19:52:44 实测到客户端
							// 自己发过一条(`from_slot=2 from_id=0 → to_slot=4 to_id=412580072`,
							// 也就是"把第 4 格那件挪到空着的第 2 格"),被拒之后**整个会话再也没发过
							// 任何移动包** —— 用户看到的就是"装扮栏里看得到、却穿不上"。
							// 端点归一(空的那头在后)见 normalizeMovePair 的取证注释。
							shuffledMove, pairOK := normalizeMoveEndpoints(move)
							if !pairOK {
								err = fmt.Errorf("avatar inventory move names no item")
								break
							}
							srcSlot, dstSlot, srcID, dstID := shuffledMove.FromSlot, shuffledMove.ToSlot, shuffledMove.FromID, shuffledMove.ToID
							if !avatarTypeRow(srcID) {
								moved, known := catalogItem(srcID)
								err = fmt.Errorf("space 1/1 move source is not an avatar (kind %q, known=%v)", moved.Kind, known)
								break
							}
							if dstID != 0 && !avatarTypeRow(dstID) {
								held, known := catalogItem(dstID)
								err = fmt.Errorf("space 1/1 move destination is not an avatar (kind %q, known=%v)", held.Kind, known)
								break
							}
							view, shuffleErr := moveAvatarWithPreview(store, *selected, shuffledMove, actorDetailEntryBody, currentSkillTrees, login567)
							if shuffleErr != nil {
								err = shuffleErr
								break
							}
							if send(1, 19, gamewire.ItemMoveAck(move.FromSpace, move.FromSlot, move.ToSpace, move.ToSlot)) != nil {
								return
							}
							frames := view.frames
							if dungeonAvatarMove {
								frames = dungeonAvatarMoveFrames567(frames)
							}
							for _, p := range frames {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
								event(map[string]any{"kind": p.Name, "role": selected.ID, "reason": "avatar_shuffle_committed", "plain_bytes": len(p.Body)})
							}
							if dungeonAvatarMove {
								if !refreshDungeonVisual567("avatar_shuffle_committed", true) {
									return
								}
								state := orderActor(uint16(selected.ID), 1)
								if send(state.Kind, state.ID, state.Body) != nil || !reapplyWeaponSkin567("avatar_shuffle_committed") {
									return
								}
							}
							if cn56 {
								if b := gamewire.AvatarSourcePositions(view.items, false); b != nil && send(0, 1437, b) != nil {
									return
								}
							}
							event(map[string]any{"kind": "avatar_shuffle_ack", "role": selected.ID, "from": srcSlot, "to": dstSlot, "template": srcID, "destination": dstID})
							continue
						case characters.IsVaultSpace(move.FromSpace) || characters.IsVaultSpace(move.ToSpace):
							if cn56 && !medicineTown() {
								err = fmt.Errorf("请在城镇或赛丽亚房间使用金库")
								break
							}
							// **金库存取(空间 2 / Safe)**:此前这条落进 default,把物品拖进
							// 金库只会拿到拒绝包,东西放不进去。容器号、容量换算与行长度的
							// 取证见 characters.VaultSpace 与 gamewire.PersonalVault 的注释。
							result, vaultErr := store.MoveVaultSlot(context.Background(), selected.ID,
								characters.VaultEndpoint{Space: move.FromSpace, Slot: move.FromSlot, Template: move.FromID},
								characters.VaultEndpoint{Space: move.ToSpace, Slot: move.ToSlot, Template: move.ToID},
								move.Amount, catalogItem)
							if vaultErr != nil {
								err = vaultErr
								break
							}
							ack := gamewire.ItemMoveAck(move.FromSpace, move.FromSlot, move.ToSpace, move.ToSlot)
							// ack 的数量 = 提交后的实际移动量(与背包移动同一条实测经验:
							// 回 0 会让客户端退回"1 个"的显示)。
							binary.LittleEndian.PutUint32(ack[4:], result.Amount)
							if send(1, 19, ack) != nil {
								return
							}
							// 两端各发一条提交后状态的增量。金库那一端必须发:被取空的格位
							// 要显式写 ^uint32(0) 才会被客户端删掉(0x14573fc... 的删除判定是
							// item+2 == -1),否则会留下一个"0 金币"的残影格 —— 参考实现
							// (115-main 的 docs/金库功能实现迁移报告.md)记录过同一现象,
							// 这里的行长度按本机 EXE 取纯 212 字节,没有照搬它的 181。
							for j := range result.Rows {
								endpoint := result.Endpoints[j]
								row := gamewire.EmptyItemRecord(endpoint.Slot)
								avatarType := false
								if result.Present[j] {
									row = gamewire.StoredItemRecord(result.Rows[j])
									// 金库(空间 2)本身不带长度前缀块,但**尾部 u32 仍按物品表类型**:
									// 把时装拖进金库时那条行要多 4 字节,否则后面的行整体错位。
									avatarType = avatarTypeRow(result.Rows[j].Template)
								}
								if send(0, 14, gamewire.SpaceItemUpdate(endpoint.Space, []gamewire.SpaceRow{{Record: row, TableTypeAtMostEleven: avatarType}})) != nil {
									return
								}
							}
							event(map[string]any{
								"kind": "vault_move_ack", "role": selected.ID,
								"from_space": move.FromSpace, "from": move.FromSlot, "from_template": move.FromID,
								"to_space": move.ToSpace, "to": move.ToSlot, "to_template": move.ToID,
								"amount": result.Amount,
							})
							continue
						default:
							err = fmt.Errorf("unsupported item move spaces %d->%d", move.FromSpace, move.ToSpace)
						}
						if err != nil {
							event(map[string]any{"kind": "item_move_rejected", "error": err.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							// 失败也要回包:客户端在等应答,不回包拖动状态会挂住。
							if send(1, 19, gamewire.ItemMoveRefusal(move.FromSpace, move.ToSpace)) != nil {
								return
							}
							// The client's local slot view may now disagree with the store (for
							// example it thought a held item's slot was empty). Re-publish the
							// authoritative bag + worn rows after a refusal so the UI converges
							// on persisted truth instead of retrying against stale slots.
							if selected != nil {
								if !refreshWorn("worn_refreshed_after_move_rejected", map[string]any{"rejected_error": err.Error()}) {
									return
								}
							}
						}
						continue
					}
					if selected != nil && cubeRules != nil && frame.Kind == 1 && frame.ID == 527 {
						opaque, choice, e := gamewire.DecodeCubeContractSelection(plain)
						run := ""
						if e == nil && !medicineTown() {
							if cubeSceneReady(tutorialSession, selected.ID) {
								run = tutorialSession.Run
							} else {
								e = fmt.Errorf("cube selection requires ready town or dungeon")
							}
						}
						seq := binary.LittleEndian.Uint16(frame.Raw[11:13])
						if e == nil {
							_, e = store.SelectCubeContract(context.Background(), selected.ID, choice, run, fmt.Sprintf("cube-select:%s:%d", base, seq), []byte{opaque, choice}, cubeRules, time.Now())
						}
						if e != nil {
							if send(1, 527, gamewire.CubeContractSelectionReply(opaque, choice, false)) != nil {
								return
							}
							continue
						}
						if send(1, 527, gamewire.CubeContractSelectionReply(opaque, choice, true)) != nil {
							return
						}
						current, e := store.CubeContractCurrent(context.Background(), selected.ID, cubeRules, time.Now())
						if e != nil {
							return
						}
						if send(0, 889, gamewire.CubeContractSnapshot(current)) != nil {
							return
						}
						cubeRole, cubeLast = selected.ID, current
						continue
					}
					if selected != nil && cubeRules != nil && frame.Kind == 1 && frame.ID == 18 {
						if req, e := characters.DecodeCubeContractMaterial(plain); e == nil {
							var useErr error
							if !cubeSceneReady(tutorialSession, selected.ID) {
								useErr = fmt.Errorf("cube consumption requires active loaded dungeon")
							} else {
								seq := binary.LittleEndian.Uint16(frame.Raw[11:13])
								_, _, useErr = store.ConsumeCubeContract(context.Background(), selected.ID, req, tutorialSession.Run, fmt.Sprintf("cube-consume:%s:%d", base, seq), cubeRules, time.Now(), cubeFreeMaterials(tutorialSession))
							}
							if send(1, 18, gamewire.SkillMaterialReplyReason(req.Space, req.Slot, req.Count, req.Reason, useErr == nil)) != nil {
								return
							}
							if useErr == nil {
								rows, revision, e := store.SharedMaterialRows(context.Background(), selected.ID)
								if e != nil {
									return
								}
								body, e := gamewire.SharedMaterialSnapshot(rows)
								if e != nil || send(0, 13, body) != nil {
									return
								}
								materialRole, materialRevision = selected.ID, revision
							}
							continue
						}
					}
					if selected != nil && frame.ID == 18 && frame.Kind == 1 {
						// 丢弃物品(ENUM_CMDPACKET_DELETE_ITEM)。用户 v78 实测反馈
						// "无法正常丢弃 然后也无法挪动了":客户端发出 CMD18 后一直等应答,
						// 服务端此前没有任何分支,确认框不关、后续拖动也一起被挡住。
						// 请求排布与 NOTI18 排布见 internal/characters/discard.go 与
						// internal/gamewire/discard.go 的取证注释。
						request, err := characters.DecodeItemRemoval(plain)
						if err == nil && request.Reason == 2 {
							seq := binary.LittleEndian.Uint16(frame.Raw[11:13])
							reply, replay, useErr := skillMaterials.apply(tutorialSession, selected.ID, seq, request)
							if useErr == nil && !replay && tutorialSession != nil && !freeSkillMaterials(tutorialSession) {
								activity.passGain567(fmt.Sprintf("cube:%s:%d", base, seq), map[string]uint32{"UseSkill_Cube": 1})
							}
							if send(1, 18, reply) != nil {
								return
							}
							if useErr == nil && !replay && characters.IsSharedSlotCN(request.Slot) && refreshMaterials() != nil {
								return
							}
							record := map[string]any{"kind": "skill_material", "role": selected.ID, "sequence": seq, "slot": request.Slot, "item": request.Template, "count": request.Count, "replay": replay}
							if useErr != nil {
								record["kind"], record["error"] = "skill_material_rejected", useErr.Error()
								if !replay && send(0, 12, entryNotice(uint16(selected.ID), useErr)) != nil {
									return
								}
							}
							event(record)
							continue
						}
						if err == nil && request.Space != 0 {
							// 只处理实测过的空间(主背包),其它空间没有取证,如实拒绝。
							err = fmt.Errorf("discard from space %d is not sourced", request.Space)
						}
						var discarded characters.Item
						if err == nil {
							discarded, err = store.Discard(context.Background(), selected.ID, request)
						}
						if err != nil {
							event(map[string]any{"kind": "discard_rejected", "error": err.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							// 失败也要回包:不回包客户端的丢弃确认框会一直挂着。
							if send(1, 18, characters.Refusal()) != nil {
								return
							}
							continue
						}
						if send(1, 18, gamewire.DiscardAck(request.Body)) != nil {
							return
						}
						// NOTI18(gamewire.DeletedItems)本轮**不发**:应答正文里的条目已经会让
						// 客户端自己按条目刷新管理器,而 2026-09-16 实测发空正文应答时客户端
						// 闪退,先把新包数量压到最少定位原因;NOTI13 权威快照紧随其后,背包显示
						// 仍然正确。若实测发现客户端需要 NOTI18 才摘格子,再把它加回来。
						items, itemErr := store.Items(context.Background(), selected.ID)
						if itemErr != nil {
							event(map[string]any{"kind": "discard_snapshot_error", "error": itemErr.Error()})
							continue
						}
						gold, _ := store.Gold(context.Background(), selected.ID)
						if send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
							return
						}
						event(map[string]any{"kind": "item_discarded", "role": selected.ID, "slot": request.Slot, "template": request.Template, "count": request.Count, "remaining": discarded.Quantity})
						continue
					}
					if selected != nil && frame.ID == 707 && frame.Kind == 1 {
						// CMD707 ENUM_CMDPACKET_SHOP_PURCHASE_COUNT:商城/面板上的
						// "这件东西我还能买几次"查询(请求正文 = u32 商品号,见
						// characters.DecodeShopPurchaseCountQuery 的取证)。
						//
						// 客户端对 707 **有**接收处理器 0x1456E8C80,此前服务端从不回答
						// (177 个会话、330 次请求,本机全量审计里排第 6),它每次开商城
						// 都白等一次。应答形状见 gamewire.ShopPurchaseCounts:六段
						// "段计数 + 条目"是**无条件**读的,最小正文 = 1 分发标志 + 24 字节。
						//
						// 按商店区分角色累计购买和账号累计兑换，未记录的商店保留空列表。
						query, qerr := characters.DecodeShopPurchaseCountQuery(plain)
						if qerr != nil {
							event(map[string]any{"kind": "shop_purchase_count_rejected", "error": qerr.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							continue
						}
						if isAbyssScaleShopQuery(query.ItemID) {
							if !sendAbyssScaleCounts(store, selected.ID, true, send, event) {
								return
							}
							continue
						}
						if eventExchangeRules != nil && eventExchangeRules.OnQuery(query.ItemID) {
							if e := sendEventExchangeCounts567(store, selected.ID, eventExchangeRules, time.Now(), true, send); e != nil {
								return
							}
							continue
						}
						if login567 && isOdysseyShopQuery567(query.ItemID) {
							if !odysseyCounts567(store, selected.ID, send, event) {
								return
							}
							continue
						}
						if cn567 && query.ItemID == championshipNPC567 {
							if !championshipCounts567(store, selected.ID, send, event) {
								return
							}
							continue
						}
						if send(1, 707, gamewire.ShopPurchaseCounts(nil)) != nil {
							return
						}
						event(map[string]any{"kind": "shop_purchase_count_sent", "role": selected.ID, "item": query.ItemID, "records": 0, "bytes": len(gamewire.ShopPurchaseCounts(nil))})
						continue
					}
					if selected != nil && frame.ID == 2036 {
						// CMD2036 ENUM_CMDPACKET_CERASHOP_ACTION:17 字节正文
						// (发送器 0x140ACC000 只写一段固定 0x11=17 字节,末 4 字节是入参
						// ecx;本机 104 份抓包、64 个会话,长度全为 24 = 17 + 密文补齐)。
						// 客户端对 2036 **没有**接收处理器,所以这里只留证、不回包、不改状态:
						// 17 字节里前 13 字节的来源没取证,按它改任何东西都是猜。
						event(map[string]any{"kind": "cerashop_action_observed", "role": selected.ID, "bytes": len(plain), "request_hex": fmt.Sprintf("%x", plain), "reply": "none (client has no 2036 handler)"})
						continue
					}
					if selected != nil && frame.ID == 63 {
						// CMD63 ENUM_CMDPACKET_CERA:客户端周期性问点券余额(空请求)。
						// 应答不是命令包 —— 客户端对 CMD63 没有命令处理器,余额是
						// **NOTI53** 推下来的(见 gamewire.CeraBalance 的取证注释)。
						ceraNow, ceraErr := store.Cera(context.Background(), selected.ID, wallet.Cera)
						if ceraErr != nil {
							event(map[string]any{"kind": "cera_read_failed", "error": ceraErr.Error()})
							continue
						}
						if sendErr := send(0, 53, gamewire.CeraBalance(ceraNow, wallet.Token, wallet.HappyToken)); sendErr != nil {
							return
						}
						event(map[string]any{"kind": "cera_balance_sent", "reason": "cmd63", "role": selected.ID, "cera": ceraNow})
						// **不要在这里加"通知打标"之类的试验发包**:2026-09-16 实测,空正文的
						// NOTI29(`cmd=29 bytes=0`)发出后约 2 秒客户端就 0xC0000005 闪退
						// (见 runtime/diagnostic-v78-20260916-234921/events.jsonl 与 client.log),
						// 之前几次"进游戏/买时装就闪退"都是它。任何空正文的通知都不能发。
						continue
					}
					if selected != nil && frame.ID == 64 && frame.Kind == 1 {
						// CMD64 ENUM_CMDPACKET_BUY_CERASHOP_ITEM:商城(点券)购买。请求排布与
						// 应答形状见 characters.DecodeCeraPurchase / gamewire.CeraPurchaseAck
						// 的取证注释(用 2026-09-16 用户真实购买捕获核对过请求)。
						purchase, err := characters.DecodeCeraPurchase(plain)
						var product catalog.CeraShopProduct
						var quote shopQuote
						var bonuses []characters.ShopBonus
						var missingCommodity uint32
						var granted characters.Item
						var after uint32
						if err == nil && len(purchase.Items) != 1 {
							err = fmt.Errorf("only single-row cera purchases are sourced")
						}
						if err == nil {
							row, known := ceraShop.Product(purchase.Items[0].CommodityID)
							if !known {
								missingCommodity = purchase.Items[0].CommodityID
								err = fmt.Errorf("commodity %d is absent from the cera shop catalog", missingCommodity)
							} else {
								product = row
								quote, err = quoteShopProduct(product, purchase.Items[0].Quantity)
								if err == nil && login567 && !catalog.CharacterPassTicketAllowed567(product.ItemID, selected.Profession, selected.Growth, selected.Level) {
									err = characters.ErrPassRole567
								}
								if err == nil && cn56 {
									err = medicines.checkPurchase(product.ItemID)
									if err == nil {
										bonuses, err = danjinBonuses.quote(product, quote)
									}
								}
							}
						}
						coinSeq := binary.LittleEndian.Uint16(frame.Raw[11:13])
						deathPurchase := false
						if err == nil {
							deathPurchase, err = deathShopRequest(tutorialSession, selected.ID, product, coinSeq)
							if deathPurchase && (quote.packs != 1 || soloDeathDeadline(tutorialSession, townSession, selected).IsZero()) {
								err = fmt.Errorf("revive purchase outside solo dungeon")
							}
						}
						var placement characters.ItemPlacement
						if err == nil {
							// 商城物品的种类看它自己的 PVF 脚本(已并进商城目录),
							// 不去查掉落/任务/商店目录——那两份目录里没有商城货。
							placement = characters.ItemPlacement{Template: product.ItemID, Stackable: product.Stackable, StackLimit: product.StackLimit}
							if cn56 && product.Section == "[extend]" && store.IsVaultProduct(product.CommodityID, product.ItemID) {
								if !medicineTown() {
									err = fmt.Errorf("请在城镇或赛丽亚房间升级金库")
								}
								placement.VaultCommodity = product.CommodityID
							}
							placement.SeasonQuota = season567.quota(product.CommodityID, time.Now())
							if rule, ok := cashLimitRules[product.CommodityID]; ok && placement.SeasonQuota == nil {
								window, limitErr := rule.Window(time.Now())
								if limitErr != nil {
									err = limitErr
								} else {
									placement.NativeQuota = &characters.NativeCashQuota{Commodity: product.CommodityID, Maximum: rule.Maximum, Packs: quote.packs, AccountWide: rule.AccountWide, Window: window}
								}
							}

							switch {
							case product.Section == "[avatar]":
								// 时装落装扮背包(空间 1)。空间 1 的**投递**只有 NOTI14 一条路:
								// 这里走 id 14 是**实现选择**,不是"客户端读不了 id 13"——
								// 订正(2026-09-17,v90):NOTI13 的列表类型 1 **能带记录**
								// (见 gamewire.AvatarInventoryInit / SpaceItemUpdate 的取证)。
								// 时装增量走 id 14,且它的行要带 4 字节类型扩展。
								placement.Avatar = true
							case product.Stackable:
								min, max, ok := characters.StackableSlotRange(product.Kind)
								if !ok {
									err = fmt.Errorf("commodity %d grants kind %q with no sourced bag page", product.CommodityID, product.Kind)
								}
								placement.SlotMin, placement.SlotMax = min, max
							default:
								// 装备:进主背包 9-64(与 placeEquipment 同一规则)。这里不查身位映射,
								// 因为"能不能放进背包"与"能不能穿上"是两件事,身位只影响后者。
								placement.SlotMin, placement.SlotMax = 9, 64
							}
						}
						if err == nil {
							origin := fmt.Sprintf("cerashop:%d:%d:%d", selected.ID, product.CommodityID, time.Now().UnixNano())
							if placement.NativeQuota != nil || placement.SeasonQuota != nil {
								origin = fmt.Sprintf("cerashop:%s:%d", base, coinSeq)
							}
							after, granted, err = store.PurchaseShopProduct(context.Background(), selected.ID, quote.cera, quote.gold, origin, placement, quote.units, bonuses...)
						}
						if err != nil {
							event(map[string]any{"kind": "cera_purchase_rejected", "error": err.Error(), "missing_commodity": missingCommodity, "role": selected.ID, "request_hex": fmt.Sprintf("%x", plain)})
							// 失败也回包:客户端在等应答。同时照推一次余额,窗口里的数字不会停在旧值。
							if send(1, 64, gamewire.CeraPurchaseFailure()) != nil {
								return
							}
							message := shopRefusal(err, missingCommodity, quote)
							if body, noticeErr := gamewire.SystemNotice(uint16(selected.ID), message); noticeErr == nil {
								if send(0, 12, body) != nil {
									return
								}
							}
							now, ceraErr := store.Cera(context.Background(), selected.ID, wallet.Cera)
							if ceraErr == nil {
								if send(0, 53, gamewire.CeraBalance(now, wallet.Token, wallet.HappyToken)) != nil {
									return
								}
							}
							continue
						}
						// 分类传 -1(全表扫描):商城对象里的分区下标是 0..34,填商品号会让客户端
						// 寻址到分区向量外面闪退(见 gamewire.CeraPurchaseAck 的取证注释)。
						//
						// 奖励行留给"商城购物奖励"赠品:普通购买为 0 行。购买物本身由商品号在客户端的
						// 商城目录里查表显示,实际到账由随后的背包/装扮更新完成;把商品塞进奖励行会让
						// 客户端按赠品流程处理,等待窗反而收不掉(2026-09-17 实测)。
						//
						// 尾部第 ③ 个 u32 必须是**本次成交数量**:处理器入口拿它调
						// 0x140AC95E0(ctx, 商品号, -1, 数量) 结清客户端购物车表项。数量对不上时表项
						// 留着,成功处理器末尾的 `cmp [ctx+0x1420], 0` 判定未结清,直接跳过 E7C 等待窗
						// 关闭与 E77 结果窗创建 —— 这就是"回包到了、弹窗不消失"的成因。
						ack := shopPurchaseAck(product.CommodityID, quote.packs, bonuses)
						// The client sends CMD64 before it commits the purchase controller state
						// (sender 0x1402B9754 returns, then writes state 3/1 at +0x88/+0x8D).
						// A loopback reply arrived in about 1.5 ms and ran the handler's B3B-window
						// close before that state/window registration completed. Give the UI one
						// frame to finish the send path; this is applied only after the atomic
						// checkout has committed and before the single authoritative ACK.
						time.Sleep(100 * time.Millisecond)
						// 顺序照参考实现(90CN):应答 → 余额 → 主背包权威快照。
						//
						// 2026-09-17 已定位"正在购买,请稍候"的两个成因:①成功体漏了尾部 3×u32+u8,
						// 读包器下溢触发 CMD217;②尾部第 ③ 个 u32(成交数量)没给,购物车表项不结清。
						// 现在整包 37 字节(零赠品行)且带数量。历史 24/44/65/85/86/108/129/130/233
						// 试验包、重复应答、NOTI64 与 CMD22/CMD2036 解锁都不要恢复。
						if send(1, 64, ack) != nil {
							return
						}
						if send(0, 53, gamewire.CeraBalance(after, wallet.Token, wallet.HappyToken)) != nil {
							return
						}
						if placement.VaultCommodity != 0 {
							packets, vaultErr := vaultUpgradeRepliesCN(store, selected.ID, granted.Space, true)
							if vaultErr != nil {
								event(map[string]any{"kind": "vault_purchase_refresh_error", "error": vaultErr.Error()})
								return
							}
							for _, p := range packets {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
							}
						}
						if characters.IsFixedInventoryTicket(product.ItemID) {
							level, err := store.InventoryExpansion(context.Background(), selected.ID)
							if err != nil || cn56 && send(0, 66, gamewire.InventoryExpansionNotice(level)) != nil ||
								!cn56 && send(0, 297, []byte{byte(level)}) != nil {
								return
							}
						}
						if store.IsShopContract(product.ItemID) && sendShopContracts(store, selected.ID, send) != nil {
							return
						}
						if placement.Avatar && granted.Space == 1 {
							// 时装:投递空间 1 的那一条(NOTI14)。行形状按客户端自己的读序:
							// 212 记录 + 两段长度前缀块 + 尾部 u32 = **224 字节**(取证见
							// gamewire.SpaceItemUpdate;修正前的 212+4 = 216 少 8 字节,
							// 会让客户端把下一行的记录当成"块长度"读走)。
							// 扩展字段先给 0:客户端对类型 > 11 的物品也拿 0 走同一条容器接口
							// (构造默认值);时装该字段的取值语义(待实测)未定。
							row := gamewire.SpaceRow{Record: gamewire.StoredItemRecord(granted), TableTypeAtMostEleven: true}
							if send(0, 14, gamewire.SpaceItemUpdate(1, []gamewire.SpaceRow{row})) != nil {
								return
							}
						} else {
							items, itemErr := store.Items(context.Background(), selected.ID)
							gold, goldErr := store.Gold(context.Background(), selected.ID)
							if itemErr != nil || goldErr != nil || send(0, 13, gamewire.MainInventorySnapshotWithCurrency(items, gold, walletRows)) != nil {
								return
							}
						}
						if product.ItemID == 1 && granted.Space == 0 && granted.Slot == 1 {
							if send(0, 14, gamewire.ReviveCoinUpdate(granted.Quantity)) != nil {
								return
							}
							if deathPurchase {
								tutorialSession.PurchasedRevival(coinSeq, time.Now())
							}
						}
						event(map[string]any{"kind": "cera_purchase_settled", "role": selected.ID, "commodity": product.CommodityID, "item": product.ItemID, "count": quote.units, "packs": quote.packs, "gold_price": quote.gold, "cera_price": quote.cera, "cera_after": after, "slot": granted.Slot, "death_purchase": deathPurchase})
						continue
					}
					if selected != nil && frame.ID == 22 {
						// 出售物品。客户端在发出 CMD22 的同时把全局 SELL_ITEM 包锁
						// (0x14F07EB00)置 1,只有 CMD22 的应答(成功或失败都算)
						// 才会在 0x1456e5a97 把它清掉。服务端此前完全不应答,
						// 所以 2026-09-16 v75 里那一次出售之后,确认框的"确定"和
						// 一键出售窗口的"出售"按钮就都变成静默无效了。
						request, err := characters.DecodeSellRequest(plain)
						if err == nil && (len(deferredBirth) > 0 || tutorialSession != nil && tutorialSession.Active && !tutorialSession.Loaded) {
							err = fmt.Errorf("sell request while loading")
						}
						var sold []characters.SoldItem
						var gold uint32
						if err == nil {
							sold, gold, err = store.SellItems(context.Background(), selected.ID, request, saleValue)
						}
						var items []characters.Item
						if err == nil {
							items, err = store.Items(context.Background(), selected.ID)
						}
						if err != nil {
							event(map[string]any{"kind": "sell_rejected", "error": err.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							// 失败也必须回包,否则客户端的包锁永远解不开。
							if send(1, 22, characters.Refusal()) != nil {
								return
							}
							continue
						}
						if send(1, 22, gamewire.SoldItems(gold, sold)) != nil ||
							send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
							return
						}
						rows := make([]map[string]any, 0, len(sold))
						for _, r := range sold {
							value, price, priceErr := gameplay.ItemPrices(r.Template)
							row := map[string]any{"slot": r.Slot, "template": r.Template, "quantity": r.Quantity, "unit": r.Unit, "source_value": value, "source_price": price}
							if priceErr != nil {
								row["source_error"] = priceErr.Error()
							}
							rows = append(rows, row)
						}
						event(map[string]any{"kind": "sell_settled", "role": selected.ID, "npc": request.NPC, "param": request.Param, "gold": gold, "rows": rows})
						continue
					}
					if selected != nil && frame.Kind == 1 && (frame.ID == 28 || cn56 && frame.ID == 2179) {
						p, err := starter.Profession(selected.Profession)
						if err == nil && (len(deferredBirth) > 0 || tutorialSession != nil && tutorialSession.Active && !tutorialSession.Loaded) {
							err = fmt.Errorf("skill move while loading")
						}
						var next [2][]gamewire.Skill
						var ack []byte
						if err == nil {
							if frame.ID == 2179 {
								next, ack, err = moveSkillBatch(p, currentSkillTrees, plain)
							} else {
								next, ack, err = changeSkillSlots(p, currentSkillTrees, plain)
							}
						}
						if err == nil {
							err = store.SaveSkillLayout(context.Background(), selected.ID, starter.Source.Checksum, storedSkillLayout(next))
						}
						if err != nil {
							event(map[string]any{"kind": "skill_move_rejected", "error": err.Error()})
							if send(1, frame.ID, characters.Refusal()) != nil {
								return
							}
						} else {
							currentSkillTrees = next
							lastSkill.remember(frame.ID, binary.LittleEndian.Uint16(frame.Raw[11:13]), plain, ack)
							if send(1, frame.ID, ack) != nil {
								return
							}
							if frame.ID == 2179 {
								event(map[string]any{"kind": "skill_batch_saved", "role": selected.ID, "tree": plain[0], "count": plain[1]})
							} else {
								event(map[string]any{"kind": "skill_layout_saved", "role": selected.ID, "tree": plain[0], "from": plain[1], "to": plain[2]})
							}
						}
						continue
					}
					if cn56 && selected != nil && frame.Kind == 1 && len(frame.Raw) >= 13 && frame.ID == 2266 {
						key := fmt.Sprintf("armory:%s:%d:%d", base, frame.ID, binary.LittleEndian.Uint16(frame.Raw[11:13]))
						ready := townSession != nil && len(deferredBirth) == 0 && (tutorialSession == nil || !tutorialSession.Active)
						response, changeErr := armory.createEquipment(store, *selected, key, plain, ready)
						latest, err := store.Items(context.Background(), selected.ID)
						gold, goldErr := store.Gold(context.Background(), selected.ID)
						if err != nil || goldErr != nil || send(0, 13, gamewire.MainInventorySnapshot(latest, gold)) != nil ||
							!sendArmory(selected.ID, latest) || send(1, frame.ID, response) != nil {
							return
						}
						if changeErr != nil {
							event(map[string]any{"kind": "armory_create_rejected", "role": selected.ID, "error": changeErr.Error()})
							if notice, err := gamewire.SystemNotice(uint16(selected.ID), armoryCreateNotice(changeErr)); err == nil && send(0, 12, notice) != nil {
								return
							}
						}
						continue
					}
					if login567 && selected != nil && frame.Kind == 1 && len(frame.Raw) >= 13 && frame.ID == 2381 {
						key := fmt.Sprintf("primer:%s:%d", base, binary.LittleEndian.Uint16(frame.Raw[11:13]))
						ready := medicineTown() && !normalGate && !selectorReturnPending && !landingPending && nextDungeon == nil && len(deferredBirth) == 0 && (tutorialSession == nil || !tutorialSession.Active)
						response, changeErr := armory.changePrimer567(store, *selected, key, plain, oathSeason, ready, *soleUseVault567)
						if changeErr != nil {
							packets, syncErr := primerTitleCompletion567(plain, nil, pvfEquipment, selected.Level, response)
							if syncErr != nil || !sendRaid(packets) {
								return
							}
							event(map[string]any{"kind": "armory_primer_transform_rejected", "role": selected.ID, "error": changeErr.Error()})
							if msg, err := gamewire.AwakeningFailureNotice567("誓约/星蕴石变换失败，未扣除材料。"); err == nil && send(0, 488, msg) != nil {
								return
							}
							continue
						}
						latest, err := store.Items(context.Background(), selected.ID)
						if err != nil {
							return
						}
						// Match the current native C2259 ordering: update precise actual
						// equipped rows before acknowledging the completed exchange.
						// The existing full refresh, materials and journal still follow.
						titlePackets, syncErr := primerTitleCompletion567(plain, latest, pvfEquipment, selected.Level, response)
						if syncErr != nil {
							event(map[string]any{"kind": "armory_primer_title_sync_error", "role": selected.ID, "error": syncErr.Error()})
							// A committed transaction remains successful even if the
							// narrow projection cannot be built.
							if send(1, frame.ID, response) != nil {
								return
							}
						} else {
							if !sendRaid(titlePackets) {
								return
							}
							event(map[string]any{"kind": "armory_primer_title_rows_before_ack", "role": selected.ID, "count": len(titlePackets) - 1})
						}
						if !refreshWorn("armory_primer_transform_saved", map[string]any{"command": frame.ID}) || !sendArmory(selected.ID, latest) {
							return
						}
						if err := refreshMaterials(); err != nil {
							return
						}
						if eventInventoryActive {
							rows, rev, eventErr := store.EventAccountInventory567(context.Background(), selected.ID)
							if eventErr != nil {
								return
							}
							payload, eventErr := eventInventorySnapshot567(rows)
							if eventErr != nil || send(0, 13, payload) != nil {
								return
							}
							eventInvRole, eventInvRevision = selected.ID, rev
						}
						event(map[string]any{"kind": "armory_primer_transform_committed", "role": selected.ID})
						if notice, err := gamewire.AwakeningFailureNotice567("誓约/星蕴石变换完成。"); err == nil && send(0, 488, notice) != nil {
							return
						}
						continue
					}
					if cn56 && selected != nil && frame.Kind == 1 && len(frame.Raw) >= 13 && (frame.ID == 2260 || frame.ID == 2474) {
						key := fmt.Sprintf("armory:%s:%d:%d", base, frame.ID, binary.LittleEndian.Uint16(frame.Raw[11:13]))
						ready := townSession != nil && len(deferredBirth) == 0 && (tutorialSession == nil || !tutorialSession.Active)
						response, changeErr := armory.changeEquipment(store, *selected, frame.ID, key, plain, ready)
						if send(1, frame.ID, response) != nil {
							return
						}
						if changeErr != nil {
							event(map[string]any{"kind": "armory_transform_rejected", "role": selected.ID, "command": frame.ID, "error": changeErr.Error()})
							if notice, err := gamewire.SystemNotice(uint16(selected.ID), armoryNotice(changeErr)); err == nil && send(0, 12, notice) != nil {
								return
							}
							continue
						}
						latest, err := store.Items(context.Background(), selected.ID)
						if err != nil {
							event(map[string]any{"kind": "armory_transform_refresh_error", "role": selected.ID, "error": err.Error()})
							return
						}
						if !sendArmory(selected.ID, latest) || !refreshActorDetail("armory_transform", latest, selected.ID, true) ||
							!refreshWorn("armory_transform_saved", map[string]any{"command": frame.ID}) {
							return
						}
						continue
					}
					if login567 && selected != nil && frame.Kind == 1 && frame.ID == 235 && expertDisjoint567Enabled {
						admission, admissionErr := gamewire.DecodeExpertDisjoint567(plain)
						if admissionErr != nil || !expertDisjointAllowed567(tutorialSession, selected.ID, admission, medicineTown(), raid.roster.Key != 0 || raid.rule.Raid != 0, len(deferredBirth) != 0 || selectorReturnPending || landingPending || nextDungeon != nil) {
							event(map[string]any{"kind": "personal_disjoint_scene_rejected", "role": selected.ID, "request_hex": fmt.Sprintf("%x", plain), "error": fmt.Sprint(admissionErr)})
							if send(1, 235, gamewire.DisjointFailureCN(19)) != nil {
								return
							}
							continue
						}
						ctx := context.Background()
						machine := disjointMachine{rules: disjointRules, armory: armory, stacks: upgradeTickets, names: itemNames, activity: &activity}
						req, rows, err := machine.exchangeExpert567(ctx, store, *selected, fmt.Sprintf("%s:%d", base, binary.LittleEndian.Uint16(frame.Raw[11:13])), plain, qc.Source.Checksum)
						if err != nil {
							event(map[string]any{"kind": "personal_disjoint_exchange_rejected", "role": selected.ID, "request_hex": fmt.Sprintf("%x", plain), "error": err.Error()})
							if send(1, 235, gamewire.DisjointFailureCN(19)) != nil {
								return
							}
							continue
						}
						items, err := store.Items(ctx, selected.ID)
						if err != nil {
							return
						}
						gold, err := store.Gold(ctx, selected.ID)
						if err != nil {
							return
						}
						state, err := store.ProjectedExpertJob567(ctx, selected.ID)
						if err != nil {
							return
						}
						reply, err := gamewire.ExpertDisjointReply567(req, rows, gold, state.Endurance)
						if err != nil || send(1, 235, reply) != nil {
							return
						}
						if send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
							return
						}
						info, err := gamewire.ExpertJobInfo(state)
						if err != nil || send(0, 205, info) != nil {
							return
						}
						journal, err := armory.snapshot(store, selected.ID, items, itemNames)
						if err != nil || send(0, 2610, journal) != nil || !syncStarShards567("personal_disjoint_committed") {
							return
						}
						if questSession != nil {
							qp, err := questSession.Refresh()
							if err != nil {
								return
							}
							for _, p := range qp {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
							}
						}
						continue
					}
					if selected != nil && frame.ID == 26 && armory != nil {
						if frame.Kind != 1 || len(frame.Raw) < 13 {
							continue
						}
						ctx := context.Background()
						machine := disjointMachine{rules: disjointRules, armory: armory, stacks: upgradeTickets, names: itemNames, activity: &activity}
						key := fmt.Sprintf("%s:%d", base, binary.LittleEndian.Uint16(frame.Raw[11:13]))
						var rows []characters.DisjointResult
						var replay bool
						var exchangeErr error
						req, reqErr := gamewire.DecodeDisjointRequest(plain)
						if reqErr != nil {
							exchangeErr = reqErr
						} else if townSession == nil || len(deferredBirth) > 0 || tutorialSession != nil && tutorialSession.Active && !delilahDisjointAllowed567(tutorialSession, selected.ID, req) {
							exchangeErr = fmt.Errorf("disjoint requires a loaded town actor or cleared-room Delilah")
						} else {
							rows, replay, exchangeErr = machine.exchange(ctx, store, selected.ID, key, plain)
						}
						if exchangeErr != nil {
							event(map[string]any{"kind": "equipment_disjoint_rejected", "role": selected.ID, "error": exchangeErr.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							if !sendRaid(disjointRejected(selected.ID, exchangeErr)) {
								return
							}
							continue
						}
						if !replay {
							activity.passGain567("disjoint:"+key, map[string]uint32{"Equipment_Disjoint": uint32(len(req.SourceSlots))})
						}
						event(map[string]any{"kind": "equipment_disjoint_committed", "role": selected.ID, "source_slots": req.SourceSlots, "npc": req.Context, "reward_stacks": len(rows), "replay": replay})
						packets, refreshErr := machine.refresh(ctx, store, selected.ID, req, rows)
						if refreshErr != nil {
							event(map[string]any{"kind": "equipment_disjoint_refresh_error", "error": refreshErr.Error()})
							return
						}
						if !sendRaid(packets) || !syncStarShards567("equipment_disjoint_committed") {
							return
						}
						continue
					}
					if selected != nil && frame.ID == 26 {
						request, requestErr := gamewire.DecodeDisjointRequest(plain)
						if requestErr == nil && (len(deferredBirth) > 0 || tutorialSession != nil && tutorialSession.Active) {
							requestErr = fmt.Errorf("disjoint requires a loaded town actor")
						}
						var sources []characters.Item
						if requestErr == nil {
							items, e := store.Items(context.Background(), selected.ID)
							requestErr = e
							for _, wanted := range request.SourceSlots {
								var source characters.Item
								for _, item := range items {
									if item.Space == 0 && item.Slot == wanted && item.ID != 0 {
										source = item
										break
									}
								}
								if source.ID == 0 {
									requestErr = fmt.Errorf("disjoint source item absent")
									break
								}
								sources = append(sources, source)
							}
						}
						var reward catalog.DisjointReward
						var stored characters.Item
						if requestErr == nil {
							for index, source := range sources {
								one, e := gameplay.DisjointEquipment(source.Template)
								if e != nil {
									requestErr = e
									break
								}
								if index == 0 {
									reward.Template = one.Template
								} else if reward.Template != one.Template {
									requestErr = fmt.Errorf("selected equipment resolves to different base cube types")
									break
								}
								if ^uint32(0)-reward.Count < one.Count {
									requestErr = fmt.Errorf("disjoint reward total overflow")
									break
								}
								reward.Count += one.Count
							}
						}
						if requestErr == nil {
							definition, ok := gameplay.Items[reward.Template]
							if !ok || !definition.Stackable {
								requestErr = fmt.Errorf("PVF disjoint reward definition absent")
							} else {
								bounds := [2]uint16{65, 120}
								if definition.Kind == "[material]" {
									bounds = [2]uint16{121, 176}
								}
								templates := make([]uint32, len(sources))
								for index := range sources {
									templates[index] = sources[index].Template
								}
								stored, requestErr = store.DisjointEquipmentBatch(context.Background(), selected.ID, request.SourceSlots, templates, reward.Template, reward.Count, definition.StackLimit, bounds[0], bounds[1])
							}
						}
						if requestErr != nil {
							event(map[string]any{"kind": "equipment_disjoint_rejected", "error": requestErr.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							if send(1, 26, []byte{0, 4}) != nil {
								return
							}
						} else {
							items, refreshErr := store.Items(context.Background(), selected.ID)
							if refreshErr == nil {
								var gold uint32
								gold, refreshErr = store.Gold(context.Background(), selected.ID)
								if refreshErr == nil {
									if send(1, 26, gamewire.DisjointSuccess(request, stored.Slot, reward.Template, reward.Count)) != nil || send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
										return
									}
								}
							}
							if refreshErr != nil {
								event(map[string]any{"kind": "equipment_disjoint_refresh_error", "error": refreshErr.Error()})
								return
							}
							event(map[string]any{"kind": "equipment_disjoint_committed", "role": selected.ID, "source_slots": request.SourceSlots, "source_count": len(sources), "reward_slot": stored.Slot, "reward_template": reward.Template, "reward_granted": reward.Count, "reward_total": stored.Quantity, "pvf": gameplay.Rules["etc/disjoint.etc"].SHA256})
						}
						continue
					}
					if selected != nil && townSession != nil && len(deferredBirth) == 0 && (tutorialSession == nil || !tutorialSession.Active) && frame.ID == 1438 {
						if validateErr := gamewire.ValidateStoryDigestRequest(plain); validateErr != nil {
							event(map[string]any{"kind": "story_digest_rejected", "error": validateErr.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							continue
						}
						level, acceptErr := store.AcceptStoryDigest(context.Background(), selected.ID)
						if acceptErr != nil {
							event(map[string]any{"kind": "story_digest_persist_error", "error": acceptErr.Error()})
							continue
						}
						event(map[string]any{"kind": "story_digest_accepted", "role": selected.ID, "level": level})
						if send(0, gamewire.StoryDigestNotificationOpcode, gamewire.StoryDigestSnapshot(level)) != nil {
							return
						}
						event(map[string]any{"kind": "story_digest_snapshot_sent", "role": selected.ID, "level": level, "reason": "accept", "plain_bytes": gamewire.StoryDigestSnapshotSize})
						continue
					}
					if cn56 && selected != nil && frame.Kind == 1 && (frame.ID == 2347 || frame.ID == 500 || frame.ID == 502) {
						packets, comboErr := handleComboCN(store, *selected, starter, currentSkillTrees, frame.ID, plain)
						if comboErr != nil {
							event(map[string]any{"kind": "combo_rejected", "role": selected.ID, "command": frame.ID, "error": comboErr.Error()})
						} else {
							event(map[string]any{"kind": "combo_saved", "role": selected.ID, "command": frame.ID})
						}
						if !sendRaid(packets) {
							return
						}
						continue
					}
					if login567 && *skillSwitch567 && selected != nil && frame.Kind == 1 && frame.ID == 1905 {
						if switchErr := saveSkillSwitchCN(store, *selected, starter, plain); switchErr != nil {
							event(map[string]any{"kind": "skill_switch_rejected", "role": selected.ID, "error": switchErr.Error()})
						} else {
							event(map[string]any{"kind": "skill_switch_saved", "role": selected.ID})
						}
						// Legacy handler is a one-way snapshot; no fabricated S1905.
						continue
					}
					if cn56 && selected != nil && frame.Kind == 1 && (frame.ID == 331 || frame.ID == 332) {
						count, err := saveSkillCommandsCN(store, *selected, starter, frame.ID, plain)
						if err != nil {
							event(map[string]any{"kind": "skill_commands_rejected", "command": frame.ID, "role": selected.ID, "error": err.Error()})
							if send(1, frame.ID, characters.Refusal()) != nil {
								return
							}
						} else {
							event(map[string]any{"kind": "skill_commands_saved", "command": frame.ID, "role": selected.ID, "count": count})
							// S331 releases the pending edit and applies the client's local list.
							// S332 restores defaults. Neither response consumes a skill table.
							if send(1, frame.ID, []byte{1}) != nil {
								return
							}
						}
						continue
					}
					if cn56 && selected != nil && frame.Kind == 1 && len(frame.Raw) >= 13 && (frame.ID == 1532 || frame.ID == 2178 || frame.ID == 2348) {
						packets, guideErr := skillGuide.handle(store, selected.ID, frame.ID, binary.LittleEndian.Uint16(frame.Raw[11:13]), plain)
						if guideErr != nil {
							event(map[string]any{"kind": "skill_guide_rejected", "command": frame.ID, "role": selected.ID, "error": guideErr.Error()})
						} else if !sendRaid(packets) {
							return
						} else {
							event(map[string]any{"kind": "skill_guide_saved", "command": frame.ID, "role": selected.ID})
						}
						continue
					}
					if selected != nil && frame.ID == 495 {
						guide, guideErr := gamewire.ParseUiGuideCompleted(plain)
						if guideErr != nil {
							event(map[string]any{"kind": "ui_guide_rejected", "error": guideErr.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							continue
						}
						saved, saveErr := store.CompleteUIGuide(context.Background(), selected.ID, guide)
						if saveErr != nil {
							event(map[string]any{"kind": "ui_guide_persist_error", "error": saveErr.Error(), "role": selected.ID, "guide": guide})
							continue
						}
						if !saved {
							event(map[string]any{"kind": "ui_guide_not_saved", "role": selected.ID, "guide": guide})
							continue
						}
						event(map[string]any{"kind": "ui_guide_persisted", "role": selected.ID, "guide": guide})
						continue
					}
					if selected != nil && frame.ID == 2079 {
						synopsisID, synopsisErr := gamewire.ParseSynopsisReadID(plain)
						if synopsisErr != nil {
							event(map[string]any{"kind": "synopsis_read_rejected", "error": synopsisErr.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							continue
						}
						if !synopsisCatalog.Has(synopsisID) {
							event(map[string]any{"kind": "synopsis_read_ignored", "role": selected.ID, "synopsis": synopsisID, "reason": "absent_from_catalog"})
							continue
						}
						saved, saveErr := store.MarkSynopsisRead(context.Background(), selected.ID, synopsisID)
						if saveErr != nil {
							event(map[string]any{"kind": "synopsis_read_persist_error", "error": saveErr.Error(), "role": selected.ID, "synopsis": synopsisID})
							continue
						}
						if !saved {
							event(map[string]any{"kind": "synopsis_read_not_saved", "role": selected.ID, "synopsis": synopsisID})
							continue
						}
						allIDs, readErr := store.ReadSynopses(context.Background(), selected.ID)
						if readErr != nil {
							event(map[string]any{"kind": "synopsis_snapshot_read_error", "error": readErr.Error(), "role": selected.ID})
							continue
						}
						readSet := make([]int32, 0, len(allIDs))
						for _, id := range allIDs {
							if synopsisCatalog.Has(id) {
								readSet = append(readSet, id)
							}
						}
						body, buildErr := gamewire.SynopsisSnapshot(readSet)
						if buildErr != nil {
							event(map[string]any{"kind": "synopsis_snapshot_build_error", "error": buildErr.Error(), "role": selected.ID})
							continue
						}
						if send(0, gamewire.SynopsisNotificationOpcode, body) != nil {
							return
						}
						event(map[string]any{"kind": "synopsis_read_saved", "role": selected.ID, "synopsis": synopsisID, "quest": synopsisCatalog.Quests[synopsisID], "read_count": len(readSet), "plain_bytes": len(body)})
						continue
					}
					if selected != nil && frame.ID == 143 {
						flag, enabled, flagErr := characters.DecodeTutorialFlag(plain)
						if flagErr != nil {
							event(map[string]any{"kind": "tutorial_flag_rejected", "error": flagErr.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							continue
						}
						if flagErr = store.SetTutorialFlag(context.Background(), selected.ID, starter.Source.Checksum, flag, enabled); flagErr != nil {
							event(map[string]any{"kind": "tutorial_flag_persist_error", "error": flagErr.Error(), "flag": flag, "enabled": enabled})
							continue
						}
						event(map[string]any{"kind": "tutorial_flag_persisted", "role": selected.ID, "flag": flag, "enabled": enabled})
						if send(1, 143, gamewire.TutorialFlagAck()) != nil {
							return
						}
						event(map[string]any{"kind": "tutorial_flag_ack_sent", "command": 143, "flag": flag, "enabled": enabled, "plain_bytes": 16})
						if login567 && enabled && tutorialArrived567(selected.Profession, []byte{flag}) && !arrive567() {
							return
						}
						if tutorialSession == nil {
							continue
						}
					}
					if selected != nil && tutorialSession != nil && tutorialSession.Loaded && dungeonWornRefreshPending && frame.ID != 37 {
						// 客户端在 NOTI30 之后才发出的第一条请求(实测为 CMD585/1417/38)说明
						// 副本场景与本地角色已就绪;此时补发穿戴列表,重登记比较表参照物。
						dungeonWornRefreshPending = false
						if login567 {
							if !refreshDungeonVisual567("room_ready", true) {
								return
							}
							if guildProgressRules != nil && *guildStatsPreviewFlag && tutorialSession.Active && !tutorialSession.Training && !tutorialSession.CinematicOnly && tutorialSession.Run != "" && (guildTrainerDungeon.role != selected.ID || guildTrainerDungeon.run != tutorialSession.Run) {
								m, e := store.GuildTrainerMatchState567(context.Background(), "local-stage1", selected.ID, guildProgressRules, time.Now())
								if e != nil {
									event(map[string]any{"kind": "guild_trainer_match_error", "role": selected.ID, "error": e.Error()})
								} else {
									applied, e := guildTrainerDungeon.enter(selected.ID, tutorialSession.Run, m, send)
									if e != nil {
										return
									}
									if applied {
										event(map[string]any{"kind": "guild_trainer_match_activated", "role": selected.ID, "run": tutorialSession.Run, "dungeon": tutorialSession.Dungeon.ID, "buff": m.Buff, "attack": m.Attack, "critical": m.Critical, "speed": m.Speed, "four_stat": m.FourStat})
									} else {
										event(map[string]any{"kind": "guild_trainer_match_inactive", "role": selected.ID, "run": tutorialSession.Run, "dungeon": tutorialSession.Dungeon.ID})
									}
								}
							}

						} else if !refreshWorn("worn_refreshed_after_dungeon_room_ready", map[string]any{"trigger": frame.ID, "map": tutorialSession.Room.ID}) {
							return
						}
						if login567 && selected != nil {
							state := orderActor(uint16(selected.ID), 1)
							if send(state.Kind, state.ID, state.Body) != nil {
								return
							}
						}
					}
					if frame.Kind == 1 && frame.ID == 585 && raid.rule.Raid == 14 && raid.location != 0 && tutorialSession != nil && tutorialSession.Raid && tutorialSession.Active {
						// The island loader requests the raid's map state after N30.
						state := make([]byte, 16)
						state[0], state[2] = 14, 148
						if send(0, 102, state) != nil {
							return
						}
						continue
					}
					if selected != nil && tutorialSession == nil && frame.Kind == 1 && frame.ID == 43 {
						if send(1, 43, tutorial.PickupRefusal(21).Body) != nil {
							return
						}
						continue
					}
					if login567 && selected != nil && townSession != nil && questSession != nil && tutorialSession != nil && tutorialSession.Odyssey && frame.Kind == 1 && tutorialSession.Role == selected.ID {
						if frame.ID == 2062 {
							if !crossOdyssey(frame.ID, plain) {
								return
							}
							continue
						}
						if frame.ID == 72 && len(plain) >= 3 && plain[0] == 1 && plain[1] == 3 {
							if send(1, 72, gamewire.OrderNavigation(3)) != nil {
								return
							}
							continue
						}
					}
					if selected != nil && townSession != nil && tutorialSession != nil && tutorialSession.Arbitrator != nil && frame.Kind == 1 && (frame.ID == 72 || frame.ID == 1426) {
						if frame.ID == 72 {
							if !tutorialSession.Completed || !tutorial.ArbitratorExit567(plain) {
								continue
							}
							if send(1, 72, gamewire.OrderNavigation(plain[1])) != nil || !returnNormal("arbitrator_exit") {
								return
							}
						} else {
							ps, err := tutorialSession.Handle(1426, plain)
							if err == nil {
								for _, p := range ps {
									if send(p.Kind, p.ID, p.Body) != nil {
										return
									}
								}
							}
						}
						continue
					}
					if selected != nil && townSession != nil && tutorialSession != nil && tutorialSession.Order != nil && frame.Kind == 1 &&
						(frame.ID == 72 || frame.ID == 2062 || frame.ID == 45 && tutorialSession.Completed || frame.ID == 1426) {
						var tr orderTransition
						var navErr error
						if frame.ID == 1426 {
							tr.packets, navErr = tutorialSession.Settlement(frame.ID, plain)
						} else {
							tr, navErr = orderResult(tutorialSession, townSession, orderDungeons, orderLoot, itemNames, base, frame.ID, plain)
						}
						if navErr != nil {
							event(map[string]any{"kind": "order_navigation_rejected", "role": selected.ID, "command": frame.ID, "error": navErr.Error()})
							if frame.ID == 2062 && send(1, 2062, make([]byte, 16)) != nil {
								return
							}
							continue
						}
						changed := tr.next != nil || tr.town || tr.gate
						autoCardAt = time.Time{}
						if changed {
							nextDungeon, nextDungeonAt = nil, time.Time{}
							dungeonWornRefreshPending = false
							normalGate, selectorReturnPending = tr.gate || tr.next != nil, tr.town
							if tr.town {
								lastExit.record(time.Now(), townSession)
							}
							if tr.next != nil {
								tutorialSession = tr.next
							}
							selected.FatigueUsed, selected.Fatigue = tutorialSession.FatigueUsed, tutorialSession.FatigueLimit
							townSession.Role.FatigueUsed, townSession.Role.Fatigue = selected.FatigueUsed, selected.Fatigue
							if questSession != nil {
								questSession.Role.FatigueUsed, questSession.Role.Fatigue = selected.FatigueUsed, selected.Fatigue
							}
						}
						if changed && !primeTransitionAvatar567("before_order_navigation") {
							return
						}
						for _, p := range tr.packets {
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
							event(map[string]any{"kind": p.Name, "role": selected.ID, "command": p.ID, "dungeon": tutorialSession.Dungeon.ID, "plain_bytes": len(p.Body)})
							if changed && p.Kind == 0 && p.ID == 3 && !primeTransitionAvatar567("after_order_actor_state") {
								return
							}
						}
						if (tr.town || tr.gate) && questSession != nil {
							if qp, err := questSession.Refresh(); err == nil {
								for _, p := range qp {
									if send(p.Kind, p.ID, p.Body) != nil {
										return
									}
								}
							} else {
								event(map[string]any{"kind": "result_quest_restore_error", "error": err.Error()})
							}
						}
						if changed && !sendCNAlarm() {
							return
						}
						continue
					}
					if frame.ID == 44 && frame.Kind == 1 && tutorialSession != nil && tutorialSession.NightmareRecovery != nil {
						tutorialSession.NightmareRecovery.Receipt = fmt.Sprintf("%s:%d", base, binary.LittleEndian.Uint16(frame.Raw[11:13]))
					}
					if selected != nil && tutorialSession != nil && (frame.ID == 15 || frame.ID == 16 || frame.ID == 19 || frame.ID == 37 || frame.ID == 39 || frame.ID == 43 || frame.ID == 44 || frame.ID == 143 || frame.ID == 45 || frame.ID == 117 || frame.ID == 191 || frame.ID == 46 || frame.ID == 47 || frame.ID == 393 || frame.ID >= 69 && frame.ID <= 72) {
						if frame.ID == 46 && !tutorialSession.Odyssey && tutorialSession.ResultPackets == nil && questSession != nil {
							tutorialSession.QuestExperiencePreview = questSession.CompletionExperience
						}
						// The role-selection actor cannot be defeated before a real
						// duty was chosen. Don't consume its death/clear in tutorial.
						if frame.ID == 39 && run.content == 107 && run.stage == 0 && tutorialSession.Dungeon.ID == 100005112 && tutorialSession.Room.ID == 100016816 && legion.view.Role == 0 {
							event(map[string]any{"kind": "apocalypse_navigation_death_before_role", "role": selected.ID})
							continue
						}
						wasCleared := tutorialSession.RaidRoomCleared
						previousAwakening := selected.Awakening
						oldCompleted, oldFatigue := tutorialSession.Completed, tutorialSession.FatigueUsed
						conquestDeath := frame.ID == 39 && conquest.scene == tutorialSession && !tutorialSession.Dead[conquestActor(plain)]
						tutorialSession.GuildProgressRules = guildProgressRules
						tutorialSession.ExplorerRules = explorerRules
						packets, err := tutorialSession.Handle(frame.ID, plain)
						if err != nil {
							event(map[string]any{"kind": "tutorial_request_rejected", "command": frame.ID, "error": err.Error()})
							if frame.ID == 16 {
								if send(1, 16, []byte{0, 4, 0}) != nil {
									return
								}
								if (tutorialSession.Dungeon.EntryFatigue != 0 || tutorialSession.Dungeon.SeonNormal() || tutorialSession.Dungeon.SeaRoute567()) && !tutorialSession.Active {
									if send(0, 12, entryNotice(uint16(selected.ID), err)) != nil {
										return
									}
									tutorialSession = nil
								}
							}
							if frame.ID == 19 && len(plain) >= 12 {
								if send(1, 19, gamewire.ItemMoveRefusal(plain[0], plain[11])) != nil {
									return
								}
							}
							if frame.ID == 393 {
								if send(1, 393, []byte{0}) != nil {
									return
								}
							}
							continue
						}
						if conquest.scene == tutorialSession && conquest.view.Content == 32 && (frame.ID == 37 || frame.ID == 39 || frame.ID == 45) {
							if evidence := conquest.nightmareCombat.observe(time.Now(), tutorialSession, *selected, frame.ID, plain, conquestDeath); evidence != nil {
								event(evidence)
							}
						}
						if tutorialSession.Arbitrator == nil {
							activity.ordinary(*selected, tutorialSession, oldCompleted, oldFatigue)
						}
						if frame.ID == 46 && tutorialSession != nil && tutorialSession.Normal && tutorialSession.Completed &&
							!tutorialSession.Raid && !tutorialSession.Odyssey && tutorialSession.Arbitrator == nil && !tutorialSession.CinematicOnly {
							d := tutorialSession.Dungeon
							recordOathClear(*selected, 1, d.ID, d.Difficulty, tutorialSession.Run)
						}
						if guildProgressRules != nil && tutorialSession != nil && tutorialSession.Normal && !tutorialSession.Raid && !tutorialSession.Odyssey && tutorialSession.Arbitrator == nil && !oldCompleted && tutorialSession.Completed && tutorialSession.Run != "" {
							d := tutorialSession.Dungeon
							level := uint32(selected.Level)
							if d.MinimumLevel > 0 && level >= d.MinimumLevel && level-d.MinimumLevel <= 10 && !d.NoFatigue {
								kind := "ordinary"
								if d.ID == 100005014 {
									kind = "abyss"
								}
								_, e := store.RecordGuildClear(context.Background(), "local-stage1", selected.ID, guildProgressRules, kind, tutorialSession.Run, time.Now())
								if e != nil {
									event(map[string]any{"kind": "guild_clear_error", "error": e.Error()})
								}
							}
						}
						if frame.ID == 16 && tutorialSession.Dungeon.SeonNormal() {
							d := tutorialSession.Dungeon
							event(map[string]any{"kind": "seon_dungeon_started", "role": selected.ID, "dungeon": d.ID, "difficulty": d.Difficulty, "maze": d.MazeIndex, "map": tutorialSession.Room.ID})
						}
						if frame.ID == 43 {
							if tutorialSession.Arbitrator == nil {
								activity.acquired(tutorialSession, plain, catalogItem)
							}
						}
						if frame.ID == 16 && tutorialSession.Dungeon.EntryFatigue != 0 {
							selected.FatigueUsed, selected.Fatigue = tutorialSession.FatigueUsed, tutorialSession.FatigueLimit
							event(map[string]any{"kind": "order_dungeon_entered", "role": selected.ID, "dungeon": tutorialSession.Dungeon.ID, "maze": tutorialSession.Dungeon.MazeIndex, "fatigue_used": selected.FatigueUsed})
						}
						for _, p := range packets {
							if login567 && frame.ID == 16 && tutorialSession.Active && p.Kind == 0 && p.ID == 28 {
								if !primeTransitionAvatar567("before_dungeon_map") {
									return
								}
							}
							if login567 && frame.ID == 37 && tutorialSession.Active && p.Kind == 0 && p.ID == 30 {
								if !refreshDungeonVisual567("before_dungeon_loaded", false) {
									return
								}
							}
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
							os.WriteFile(filepath.Join(*out, fmt.Sprintf("%s-%s.bin", base, p.Name)), p.Body, 0600)
							event(map[string]any{"kind": p.Name, "command": p.ID, "plain_bytes": len(p.Body), "dungeon": tutorialSession.Dungeon.ID, "map": tutorialSession.Room.ID})
						}
						if frame.ID == 37 && tutorialSession.Active && !login567 && !reapplyWeaponSkin567("dungeon_loaded") {
							return
						}
						if login567 && tutorialSession.Odyssey && play.dirty {
							ctx := context.Background()
							total, e := store.TotalExperience(ctx, selected.ID)
							if e != nil {
								return
							}
							xp, e := tutorialExperiencePacket(ctx, tutorialSession, tutorialReturn{TutorialResult: characters.TutorialResult{Level: selected.Level, Total: total}})
							if e != nil || send(0, 37, xp) != nil || play.progress(*selected, send) != nil || !sendCNAlarm() {
								return
							}
							if selected.Awakening != previousAwakening && !refreshOdysseyActor(true) {
								return
							}
							event(map[string]any{"kind": "odyssey_level_granted", "role": selected.ID, "dungeon": tutorialSession.Dungeon.ID, "level": selected.Level, "clears": len(play.done)})
						}
						if conquest.scene == tutorialSession && (frame.ID == 37 || frame.ID == 39) {
							if (frame.ID == 37 || conquestDeath || course != nil && (course.ember != nil || course.dream != nil)) && !conquestRequest(frame.ID, plain) {
								return
							}
							continue
						}
						if tutorialSession.Raid && frame.ID == 37 && raid.battle != nil {
							raid.judgmentLoaded(time.Now(), &run, tutorialSession)
						}
						if tutorialSession.Raid && frame.ID == 37 && run.content >= 101 {
							if !sendRaid(legion.loaded()) {
								return
							}
						}
						if tutorialSession.Raid && frame.ID == 37 && run.content == 13 {
							if !sendRaid(gamewire.InaeLoadedPackets(run.inaeLocation(), run.started, time.Since(run.started))) {
								return
							}
						}
						if frame.ID == 39 && tutorialSession.Raid && tutorialSession.RaidRoomCleared && !wasCleared {
							event(map[string]any{"kind": "solo_boss_clear", "role": selected.ID, "content": run.content, "stage": run.stage, "dungeon": tutorialSession.Dungeon.ID, "map": tutorialSession.Room.ID})
							if raid.battle != nil && raid.judgmentBossCleared(tutorialSession) {
								run.nextAt = time.Now().Add(1500 * time.Millisecond)
							} else if run.content >= 101 {
								if !legionRequest(39, nil) {
									return
								}
							} else if run.cleared(tutorialSession) {
								run.nextAt = time.Now().Add(2500 * time.Millisecond)
							}
							continue
						}
						if frame.ID == 70 && tutorialSession.CardPhase == 2 {
							autoCardAt = time.Now().Add(4 * time.Second)
							event(map[string]any{"kind": "card_auto_select_armed", "delay_ms": 4000})
						} else if frame.ID == 71 || frame.ID == 72 || frame.ID == 16 {
							autoCardAt = time.Time{}
						}
						if login567 && tutorialSession.Odyssey && frame.ID == 72 && len(plain) >= 2 && plain[0] == 1 && plain[1] <= 2 && tutorialSession.Completed && townSession != nil {
							if plain[1] == 0 && selected.Level < journal567.MaxLevel {
								if !crossOdyssey(72, plain) {
									return
								}
							} else {
								if !resultReturnToTown("odyssey_result_town") {
									return
								}
								if plain[1] == 1 && selected.Mode == characters.CharacterModeOdyssey {
									normalGate = true
									selectorReturnPending = false
									if send(0, 26, gamewire.OrderGateNotice()) != nil || send(0, 27, make([]byte, 45)) != nil {
										return
									}
								}
							}
							continue
						}
						if frame.ID == 72 && len(plain) >= 3 && plain[0] == 1 && plain[1] == 2 && tutorialSession.Normal && tutorialSession.Completed && townSession != nil {
							if !resultReturnToTown("result_return_to_town_sent") {
								return
							}
							continue
						}
						if frame.ID == 72 && len(plain) >= 3 && plain[0] == 1 && plain[1] == 1 && tutorialSession.Normal && tutorialSession.Completed && townSession != nil && questSession != nil {
							// “开始下个任务”:客户端结果窗 146e620d0(win,3,1) 经 1449f50a0 先发 {1,1,1}
							// 再发 {1,3,1};两条都由上面的结算应答确认。action 1 之后客户端只等服务端
							// 推送(v70 实测),因此这里按当前任务表选出下一张剧情副本并定时推送
							// NOTI36/28/29;找不到候选时回退为返回城镇,不让结果窗停在等待态。
							if total, err := store.TotalExperience(context.Background(), selected.ID); err == nil {
								questSession.Role.Level = gameplay.Level(total)
							}
							next, chooseErr := questSession.NextClearMapDungeon(tutorialSession.Dungeon.ID)
							if chooseErr != nil {
								event(map[string]any{"kind": "result_next_dungeon_fallback_town", "role": selected.ID, "reason": chooseErr.Error()})
								if !resultReturnToTown("result_return_to_town_sent") {
									return
								}
								continue
							}
							session, err := tutorial.NewQuestDungeon(next, uint16(selected.ID))
							if err != nil {
								event(map[string]any{"kind": "result_next_dungeon_fallback_town", "role": selected.ID, "reason": err.Error()})
								if !resultReturnToTown("result_return_to_town_sent") {
									return
								}
								continue
							}
							session.Store = store
							session.Role = selected.ID
							session.Gameplay = &gameplay
							session.RandomOptions = &randomOptions
							session.OnClear = questSession.ClearMap
							session.Run = fmt.Sprintf("%s-normal-%d", base, time.Now().UnixNano())
							session.FatigueLimit = tutorialSession.FatigueLimit
							session.FatigueUsed = tutorialSession.FatigueUsed
							nextDungeon = session
							nextDungeonAt = time.Now().Add(time.Second)
							event(map[string]any{"kind": "result_next_dungeon_scheduled", "role": selected.ID, "dungeon": next.ID, "quest": next.QuestID, "map": session.Room.ID, "delay_ms": 1000})
							continue
						}
						if frame.ID == 37 {
							for _, p := range deferredBirth {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
								event(map[string]any{"kind": "birth_after_loading", "name": p.Name, "command": p.ID, "plain_bytes": len(p.Body)})
							}
							deferredBirth = nil
						}
					}
					// Only handle additional town operations after native 56.7.15 routes.
					if login567 && logged && selected != nil && frame.Kind == 1 && townSession != nil && townSession.Role.ID == selected.ID && len(deferredBirth) == 0 && !normalGate && !selectorReturnPending && !landingPending && nextDungeon == nil && (tutorialSession == nil || !tutorialSession.Active) && cn115TownOperation(frame.ID, townSession.Position.Town, townSession.Transient, uint32(c.Type)) {
						env := compatOpEnv{store: store, role: selected, send: send, event: event, plain: plain, raw: frame.Raw, op: frame.ID, seq: cn115Sequence(frame.Raw), session: base}
						env.itemInfo = func(id uint32) (string, bool, uint32, bool) {
							def, ok := catalogItem(id)
							return def.Kind, def.Stackable, def.StackLimit, ok
						}
						if handled, err := cn115OpsDispatch(env); handled {
							if err != nil {
								event(map[string]any{"kind": "cn115_handler_error", "command": frame.ID, "role": selected.ID, "error": err.Error()})
							}
							continue
						}
					}
					if questSession != nil && questSession.Dirty {
						packets, err := questSession.Refresh()
						if err != nil {
							return
						}
						for _, p := range packets {
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
							event(map[string]any{"kind": p.Name, "command": p.ID, "plain_bytes": len(p.Body)})
						}
					}
					if frame.ID == preloginID || frame.ID == 1554 {
						// Exact registrations: 2459 -> 14569e330; 1554 -> 1456a06a0.
						// Both success branches consume only the dispatcher's success
						// byte and advance the local login state machine.
						if frame.ID == 1554 && !prelogged {
							return
						}
						if len(plain) < 16 || binary.LittleEndian.Uint32(plain[:4]) != 12 || string(plain[4:16]) != "local-stage1" {
							return
						}
						payload := []byte{1}
						enc, e := cryptoref.EncryptPayload(keys[:334], frame.ID, payload)
						if e != nil {
							return
						}
						response := gamewire.ServerFrame(1, frame.ID, enc)
						if e = writeGame(1, frame.ID, nil, response); e != nil {
							return
						}
						prelogged = true
						if frame.ID == 1554 {
							prechecked = true
						}
						event(map[string]any{"kind": "prelogin_response", "command": frame.ID, "bytes": len(response), "identity": "synthetic_local_account"})
					}
					if frame.ID == 1 && prechecked {
						// Current CN success-path reads in 14569e860 require the
						// additional account flags absent from the old DFO fixture.
						// Local test profile: adult age 30, no PC-room, no optional
						// strings/blobs, and disabled optional service flags.
						// The uint64 at offset 5 is unconditionally read at 14569eb32.
						payload := make([]byte, 57)
						payload[0] = 1
						payload[1] = 30
						binary.LittleEndian.PutUint64(payload[5:13], uint64(time.Now().Unix()))
						enc, e := cryptoref.EncryptPayload(keys[:334], 1, payload)
						if e != nil {
							return
						}
						response := gamewire.ServerFrame(1, 1, enc)
						if e = writeGame(1, 1, nil, response); e != nil {
							return
						}
						event(map[string]any{"kind": "login_response", "plain_bytes": len(payload), "wire_bytes": len(response)})
						logged = true
					}
					if frame.ID == 8 && logged {
						// Observed request is uint16 slot (ffff for all), then mode.
						if len(plain) < 3 || plain[2] != 2 {
							event(map[string]any{"kind": "unsupported_userinfo_mode", "request_hex": fmt.Sprintf("%x", plain), "selected": selected != nil})
							continue
						}
						if e := roster(); e != nil {
							return
						}
					}
					if frame.ID == 684 && logged {
						name, _, e := characters.NameRequest(plain)
						ok := false
						if e == nil {
							ok, e = store.Available(context.Background(), name)
						}
						payload := characters.Refusal()
						if e == nil && ok {
							payload = []byte{1}
						}
						if e = send(1, 684, payload); e != nil {
							return
						}
						event(map[string]any{"kind": "name_checked", "name": name, "available": ok})
					}
					if frame.ID == 5 && logged {
						job, name, options, e := characters.CreateRequest(plain)
						var role characters.Role
						if e == nil {
							profession, err := starter.Profession(job)
							if err != nil {
								e = err
							} else if branch, err := profession.CreationPreset(options, 1); err != nil {
								e = err
							} else if branch.Index != characters.CreationGrowth(options) {
								e = fmt.Errorf("creation branch does not match current PVF")
							}
						}
						if e == nil {
							role, e = store.Create(context.Background(), name, job, options)
						}
						if e != nil {
							// The 12 creation option bytes are the client's own record of the
							// mode and growth chosen in the create dialog. Normal creation on
							// this build is 00 00 00 00 ff 00 <growth> 00 00 00 00 00; anything
							// else is retained verbatim so an unmodelled dialog mode (for
							// example the Arad Odyssey entry) can be identified from evidence
							// instead of being guessed at.
							event(map[string]any{"kind": "create_rejected", "error": e.Error(), "creation_options_hex": fmt.Sprintf("%x", options)})
							if e = send(1, 5, characters.Refusal()); e != nil {
								return
							}
							continue
						}
						if e = send(1, 5, characters.CreateSuccess(role.Slot, role.Name)); e != nil {
							return
						}
						event(map[string]any{"kind": "character_committed", "id": role.ID, "slot": role.Slot, "name": role.Name, "profession": role.Profession, "growth": role.Growth, "creation_options_hex": fmt.Sprintf("%x", role.Options)})
						if role.Mode == characters.CharacterModeOdyssey {
							// Arad Odyssey's own rule file grants [create reward] the
							// moment the character exists. The box lands in the bag the
							// entry snapshot already carries, so it shows up without a
							// separate packet: entering the role sends the space-0 list.
							if items, grantErr := odyssey.GrantCreateReward(context.Background(), store, role.ID); grantErr != nil {
								event(map[string]any{"kind": "odyssey_create_reward_failed", "role": role.ID, "error": grantErr.Error()})
							} else {
								for _, item := range items {
									event(map[string]any{"kind": "odyssey_create_reward", "role": role.ID, "item": item.Template, "slot": item.Slot, "quantity": item.Quantity})
								}
							}
						}
						store.Export(context.Background(), filepath.Join(*out, "characters.json"))
						if e = roster(); e != nil {
							return
						}
						if !enterRole(role) {
							return
						}
						lastHotkeySeq = binary.LittleEndian.Uint16(frame.Raw[11:])
						event(map[string]any{"kind": "created_character_auto_entered", "id": role.ID, "profession": role.Profession})
					}
					if frame.ID == 6 && logged {
						slot, name, err := characters.DeleteRequest(plain)
						if err == nil && selected != nil {
							err = fmt.Errorf("cannot delete while a character is entered")
						}
						if err == nil {
							err = store.Delete(context.Background(), slot, name)
						}
						if err != nil {
							event(map[string]any{"kind": "delete_rejected", "error": err.Error()})
							if send(1, 6, characters.Refusal()) != nil {
								return
							}
							continue
						}
						if send(1, 6, characters.DeleteSuccess(slot)) != nil {
							return
						}
						if roster() != nil {
							return
						}
						event(map[string]any{"kind": "character_deleted", "slot": slot, "name": name})
					}
					if frame.ID == 295 && logged {
						r, err := characters.DecodeOrder(plain)
						if err == nil && selected != nil {
							err = fmt.Errorf("roster drag while entered")
						}
						if err == nil {
							err = store.Reorder(context.Background(), r)
						}
						body := []byte{1}
						if err != nil {
							body = []byte{0, 19, 0}
							event(map[string]any{"kind": "roster_order_rejected", "error": err.Error()})
						} else {
							event(map[string]any{"kind": "roster_order_saved", "request": r})
						}
						if send(1, 295, body) != nil {
							return
						}
					}
				}
			}()
		}
	}()
	event(map[string]any{"kind": "ready", "channel": directory.Addr().String(), "game": game.Addr().String()})
	if cn567 && *seconds == 0 && directory.Addr().String() == "127.0.0.1:49400" {
		if err := waitDesktop567(*out, *dbPath, &desktopSessions); err != nil {
			event(map[string]any{"kind": "desktop_control_error", "error": err.Error()})
		} else {
			event(map[string]any{"kind": "desktop_stop"})
			return
		}
	}
	if *seconds == 0 {
		select {}
	}
	time.Sleep(time.Duration(*seconds) * time.Second)
}
