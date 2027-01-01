package main

import (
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
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Server-wide local item policy. Set once before starting any sessions.
var permanentItems bool

func main() {
	// The desktop launcher passes all server options as flag/value pairs.
	keepItems := flag.String("permanent-items", "false", "true ignores item deadlines while preserving effect durations")
	cfg := flag.String("config", "configs/channel.json", "source-derived local directory")
	directoryFixtures := flag.String("directory-fixtures", "", "optional folder containing directory.bin for msg18 only")
	directoryGID := flag.Uint64("directory-gid", 0, "fixture group to advertise (0: all groups)")
	scriptFixture := flag.String("script-fixture", "", "optional raw script.bin for msg10")
	channelPortBase := flag.Int("channel-port-base", 0, "experimental: give each directory record its own loopback game port starting at this base (0 = off)")
	localRaids := flag.String("local-raids", "false", "publish supported local raid lobbies using the active channel script (true or false)")
	activityPath := flag.String("local-activities", "", "local CN 56.5.15 activity catalog, empty disables the calendar")
	events567Path := flag.String("events-567", "", "56.7.15 DNF18 content overlay for a separate CN test database")
	out := flag.String("out", "../runtime/channel01", "probe evidence directory")
	seconds := flag.Int("seconds", 240, "bounded lifetime")
	entryGap := flag.Int("entry-gap-ms", 0, "diagnostic spacing between entry packets")
	entryLimit := flag.Int("entry-limit", 0, "diagnostic: send only first N entry-plan packets, 0 sends all")
	skipAreaBinding := flag.Bool("skip-area-binding", false, "diagnostic: omit old NOTI24 area_actor_binding entry packet")
	dbPath := flag.String("database", "../data/characters.sqlite", "persistent local character database")
	policyPath := flag.String("character-policy", "configs/characters.json", "local initial character policy")
	starterPath := flag.String("starter-catalog", "../data/catalog/starter.json", "current PVF initial attributes and skills")
	sourceChecksum := flag.String("source-pvf-sha256", "1efd0c5a1d8250656f66a874069387218766104cad515efaf1751bf3ebdc9e07", "expected decoded PVF hash; all catalogs must match")
	clientBuild := flag.String("client-build", "55.9.19.0", "exact protocol build")
	legacyCera := flag.String("legacy-role-cera", "false", "true preserves existing role wallets until explicit account migration")
	dungeonPath := flag.String("tutorial-dungeons", "../data/catalog/tutorial-dungeons.json", "current PVF tutorial rooms")
	hotbarPath := flag.String("initial-hotbar", "configs/initial-hotbar.json", "official-reference initial hotbar")
	gameplayPath := flag.String("gameplay-catalog", "../data/catalog/gameplay.json", "current PVF monster and item rules")
	pvfPath := flag.String("pvf-path", "", "optional source PVF for runtime 56.5 catalogs (etc/amplifyitem.etc, etc/upgrade.etc, etc/amplifyupgrade.etc)")
	scriptCache := flag.String("script-cache", "", "read-only merged SQLite script source, mutually exclusive with -pvf-path")
	destiny3Cache := flag.String("destiny3-town", "", "matching CN Destiny III NPC and town catalog, replaces legacy event 4171")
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
	itemNamesPath := flag.String("item-name-index", "", "optional read-only PVF item names for actionable refusals")
	channelAddr := flag.String("channel-addr", "127.0.0.1:0", "directory listener address (pin it to re-bind the same port across restarts)")
	gameAddr := flag.String("game-addr", "127.0.0.2:0", "game listener address (pin it to re-bind the same port across restarts)")
	flag.Parse()
	if *keepItems != "true" && *keepItems != "false" {
		panic("expected -permanent-items true or false")
	}
	permanentItems = *keepItems == "true"
	// 56.7 has its own login contract. The catalog overlay can also run
	// with the original V5 client for offline compatibility checks.
	login567 := *clientBuild == "56.7.15.0"
	cn56 := *clientBuild == "56.0.21.0" || login567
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
	var amplification *catalog.Amplification
	var upgradeTickets *catalog.UpgradeTicketCatalog
	var equipmentUpgrade *catalog.EquipmentUpgradeCatalog
	var forgeCatalog *catalog.ForgeCatalog
	var pvfEquipment *catalog.PVFEquipmentLookup
	var armory *armoryCatalog
	var disjointRules *catalog.CNDisjoint
	var oathRules *catalog.OathSelections
	var oathReinforce *catalog.OathReinforce567
	var oathSeason catalog.OathSeason567
	var emblemCat567 *catalog.Emblem567Catalog
	var avatarDisj567 *catalog.AvatarDisjoint567Catalog
	var avatarRecast567 *catalog.AvatarRecast567Catalog
	var inheritCat567 *catalog.EquipmentInheritance567Catalog
	var pvfArchive *pvf.Archive
	var compatCubeCatalog *catalog.CubeContractCatalog
	var compatFavorCatalog *catalog.NpcFavorCatalog
	var compatAwakeningCatalog *catalog.EquipmentAwakeningCatalog
	var cn115Cats cn115Catalogs
	var buffSwap *buffSwapRuntime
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
			}
			oathRules, loadErr = pvfEquipment.OathSelections()
			if loadErr != nil {
				fmt.Fprintf(os.Stderr, "CN oath selection unavailable: %v\n", loadErr)
			}
			oathReinforce, loadErr = catalog.LoadOathReinforce567(archive)
			if loadErr != nil {
				fmt.Fprintf(os.Stderr, "CN oath reinforcement unavailable: %v\n", loadErr)
				oathReinforce = nil
			}
			emblemCat567, loadErr = catalog.LoadEmblem567Catalog(archive)
			if loadErr != nil {
				fmt.Fprintf(os.Stderr, "CN emblem catalog unavailable: %v\n", loadErr)
				emblemCat567 = nil
			}
			resonanceCat567, loadErr = catalog.LoadSymbolResonance567Catalog(archive)
			if loadErr != nil {
				fmt.Fprintf(os.Stderr, "CN symbol resonance catalog unavailable: %v\n", loadErr)
				resonanceCat567 = nil
			}
			inheritCat567, loadErr = catalog.LoadEquipmentInheritance567Catalog(archive)
			if loadErr != nil {
				fmt.Fprintf(os.Stderr, "CN inheritance catalog unavailable: %v\n", loadErr)
				inheritCat567 = nil
			}
			if emblemCat567 != nil {
				avatarDisj567, loadErr = catalog.LoadAvatarDisjoint567Catalog(archive, emblemCat567)
				if loadErr != nil {
					fmt.Fprintf(os.Stderr, "CN avatar disjoint catalog unavailable: %v\n", loadErr)
					avatarDisj567 = nil
				}
			}
			avatarRecast567, loadErr = catalog.LoadAvatarRecast567Catalog(archive, tickets)
			if loadErr != nil {
				fmt.Fprintf(os.Stderr, "CN avatar recast catalog unavailable: %v\n", loadErr)
				avatarRecast567 = nil
			}
		}
		synopses, synopsisErr := catalog.ImportSynopsisCatalog(archive)
		if synopsisErr != nil {
			panic(fmt.Sprintf("import PVF synopsis catalog: %v", synopsisErr))
		}
		synopsisCatalog = synopses
		if cc, ccErr := catalog.ImportCubeContractCatalog(archive); ccErr == nil {
			compatCubeCatalog = cc
		} else {
			fmt.Fprintf(os.Stderr, "CN cube contract catalog unavailable: %v\n", ccErr)
		}
		if fc, fcErr := catalog.ImportNpcFavorCatalog(archive); fcErr == nil {
			compatFavorCatalog = fc
		} else {
			fmt.Fprintf(os.Stderr, "CN NPC favor catalog unavailable: %v\n", fcErr)
		}
		if ac, acErr := catalog.ImportEquipmentAwakening(archive); acErr == nil {
			compatAwakeningCatalog = ac
		} else {
			fmt.Fprintf(os.Stderr, "CN equipment awakening catalog unavailable: %v\n", acErr)
		}
		if cb, cbErr := catalog.ImportCollectBoxCatalog(archive); cbErr == nil {
			cn115Cats.collectBox = cb
		} else {
			fmt.Fprintf(os.Stderr, "CN collect box catalog unavailable: %v\n", cbErr)
		}
		if em, emErr := catalog.ImportExpertMachineCatalog(archive); emErr == nil {
			cn115Cats.expertMachine = em
		} else {
			fmt.Fprintf(os.Stderr, "CN expert machine catalog unavailable: %v\n", emErr)
		}
	}
	if e = store.OpenGameplay(context.Background()); e != nil {
		panic(e)
	}
	if cn56 {
		if e = store.EnableSharedMaterialsCN(context.Background()); e != nil {
			panic(e)
		}
	}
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
		if rewards, rewardErr := catalog.LoadTitleEmotionRewards(pvfArchive); rewardErr == nil {
			titleEmotionRewards = rewards
			fmt.Fprintf(os.Stderr, "title emotion rewards ready: quests=%d emotions=%d\n", rewards.Count(), len(rewards.Emotions()))
		} else {
			fmt.Fprintf(os.Stderr, "title emotion rewards unavailable: %v\n", rewardErr)
		}
		initWeiyangCatalog(pvfArchive, *scriptCache)
	}
	qc, e := catalog.LoadQuests(*questPath)
	if e != nil {
		panic(e)
	}
	var road *catalog.PrimevalRoad
	var activities *localActivities
	var events567 *pvf.Archive
	var ascensionScene *catalog.Dungeon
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
			var regular *catalog.PassEvent567
			passPath := filepath.Join(filepath.Dir(*scriptCache), "pass-event-2763.json")
			if loaded, perr := catalog.LoadPassEvent567(passPath); perr != nil {
				fmt.Println("pass event 2763 catalog unavailable:", perr)
			} else {
				regular = loaded
			}
			initPassRuntime567(activities.passes567, regular, upgradeTickets)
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
	recruitment := make(map[uint32]catalog.RaidRecruitment)
	if *localRaids == "true" {
		if cn56 && pvfArchive != nil && pvfArchive.Format() == pvf.FormatScriptCache {
			conquests, e = loadConquests(pvfArchive)
			if e != nil {
				fmt.Fprintln(os.Stderr, "conquest routes:", e)
			}
		}
		dirConfig, raids, e = withLocalRaids(dirConfig, channelTownTable, &wc, &qc, conquests)
		if e != nil {
			panic(e)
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
	questDungeons, e := catalog.LoadDungeons(*questDungeonPath, starter.Source.Checksum)
	if e != nil {
		panic(e)
	}
	var trainingRooms map[uint32]catalog.Dungeon
	if cn56 && pvfArchive != nil {
		var trainingErr error
		trainingRooms, trainingErr = catalog.ImportTrainingRooms(pvfArchive)
		if trainingErr != nil {
			fmt.Fprintln(os.Stderr, "training rooms unavailable:", trainingErr)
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
				orderLoot, orderErr = catalog.ImportOrderLoot(pvfArchive, &gameplay)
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
	var explorerState *explorerClub
	if login567 && pvfArchive != nil {
		explorerState, e = loadExplorerClub(pvfArchive, *adventurePath, starter.Source.Checksum, &gameplay)
		if e != nil {
			panic(fmt.Sprintf("explorer club: %v", e))
		}
		defer explorerState.Close()
		// 冒险团等级福利的通关经验加成必须在结算时生效,因此在目录加载完成后
		// 一次性注入到 tutorial 包(会话构造点分散,逐点注入容易遗漏)。
		tutorial.SetExplorerClearPercent(tutorial.NewExplorerClearPercentResolver(explorerState.catalog))
	}
	if login567 && pvfArchive != nil && pvfEquipment != nil {
		buffSwap, e = loadBuffSwapRuntime(pvfArchive, pvfEquipment)
		if e != nil {
			panic(fmt.Sprintf("buff swap catalog: %v", e))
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
		rules, vaultErr := catalog.ImportAccountVault(pvfArchive, ceraShop)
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
	catalogItem := func(id uint32) (catalog.Item, bool) {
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
	fameByTemplate = func(id uint32) (uint32, error) {
		return gameplay.EquipmentFame(id, pvfEquipment)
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
	if login567 {
		event(map[string]any{"kind": "skill_rules_567_ready", "backstep_refunds": refundedBacksteps, "reset": 483, "batch_move": 2179})
	}
	if journal567 != nil {
		event(map[string]any{"kind": "odyssey_ready", "patch": "v5", "dungeons": len(odyssey.Dungeons.Dungeons), "chapters": len(journal567.Chapters), "nodes": len(journal567.Nodes), "level_cap": journal567.MaxLevel, "shop_rows": odysseyShop.Len()})
	}
	if activities != nil {
		if cn567 {
			event(map[string]any{"kind": "client_profile_loaded", "content": "56.7.15.0", "source": activitySource567, "protocol_baseline": *clientBuild, "first_login_command": firstGate})
			if historyChoices != nil {
				event(map[string]any{"kind": "local_claims_loaded", "products": len(historyProducts), "selectors": len(historyChoices.plans), "boosters": len(historyBoosters), "passes": len(activities.passes567)})
			}
		}
		event(map[string]any{"kind": "local_activities_loaded", "ids": activities.ids, "calendar": len(activities.calendar), "boxes": len(activities.boxes), "equipment_discount": armory.eventDiscount})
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
				base := fmt.Sprintf("game-%d", time.Now().UnixNano())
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
				var lastHotkeySeq uint16
				var activity activitySession
				defer activity.stop()
				var mailAlarmRole int64
				mailAlarmCount := -1
				cnMailReady := false
				var currentSkillTrees [2][]gamewire.Skill
				var lastSkill skillReceipt
				var tutorialSession *tutorial.Session
				var destiny *destinyRun
				var trial *destiny3Run
				var corridor *cloisterRun
				var lastExit recentDungeonExit
				var preludeExit ascensionExit567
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
				// 家园入口状态:记录已下发的家园城镇与上次 C35 补发时间,
				// 对齐 C# DungeonLifeStateCn115.VillageMark / SendVillageEntryOnTownReadyAsync。
				var dnlEntryTown uint32
				var dnlEntryC35At time.Time
				// 切图进家园后的延迟补发时刻(C# ScheduleDnlOwnTownDeferredRefreshes:
				// 切图后固定 2.5s / 6s / 11s 重发 OwnTown+农田), 在主循环超时里顺序执行。
				var dnlRefreshDue []time.Time
				// 入口包严格照 C# SendVillageEntryCoreAsync 的默认掩码(221..224)下发,
				// 不再带 US225/227/230/231/232/233 这些默认不发的静态模板包。
				const dnlSelectEntryEnabled = true
				const dnlLiveEntryEnabled = true
				// All equipment refreshes need the original unexpanded template,
				// even when a CN town entry already sends its full equipment.
				var actorDetailEntryBody []byte
				actorDetailRefreshed := false
				// Inventory delivery belongs to this connection/selection, not all players.
				var avatarRowsAt time.Time
				var avatarBagPending bool
				dungeonWornRefreshPending := false
				// 房间就绪(NOTI30)后主动补发外观的时刻表与 N30 时刻。
				// 客户端在 N30 后会立刻自动发 C585 等请求(加载收尾尚未完成),
				// 不能把这条请求当成"场景就绪"就把补发提前到 N30 后 10ms;
				// 至少等 350ms 后才允许请求触发,否则按时刻表 400ms/1.2s/2.2s 补发。
				var dungeonRefreshDue []time.Time
				var dungeonReadyAt time.Time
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
				var artifactSession artifactSession567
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
				selectorReturnPending := false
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
								reinforce, rfErr := store.OathReinforceState567(context.Background(), selected.ID)
								if rfErr != nil {
									return rfErr
								}
								if err = gamewire.SetActorDetailOath565Reinforced(payload, choice, reinforce[:]); err != nil {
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
							payload, err = artifactSession.project(payload)
							if err != nil {
								return err
							}
							payload, err = withStoredOath567(store, payload, oathSeason)
							if err != nil {
								return err
							}
							var starSymbols []byte
							if selected != nil && resonanceCat567 != nil {
								starSymbols = symbolSymbols567(compatOpEnv{store: store, role: selected, resonanceCat: resonanceCat567}, selected.ID)
							}
							payload, err = withEmblems567(store, payload, starSymbols)
							if err != nil {
								return err
							}
							if selected != nil {
								payload, err = gamewire.WithOdyssey567(payload, *selected)
								if err != nil {
									return err
								}
							}
							payload, err = gamewire.ActorBasic567(payload)
							if err != nil {
								return err
							}
						}
					}
					if kind == 0 && id == 2 && selected != nil && explorerState != nil && gamewire.IsEntry565ActorDetail(payload) {
						if level, levelErr := explorerState.EffectLevel(context.Background(), store); levelErr != nil {
							event(map[string]any{"kind": "explorer_effect_error", "role": selected.ID, "error": levelErr.Error()})
						} else if patched, patchErr := gamewire.SetActorDetailExplorerLevel565(payload, level); patchErr != nil {
							event(map[string]any{"kind": "explorer_effect_error", "role": selected.ID, "error": patchErr.Error()})
						} else {
							payload = patched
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
							wire = gamewire.PackedNotificationFrameKindCN(kind, id, enc)
						} else {
							wire = gamewire.ServerFrame(kind, id, enc)
						}
					}
					e = writeGame(kind, id, payload, wire)
					if e == nil {
						if kind == 0 && id == 23 && (len(payload) < 10 || binary.LittleEndian.Uint32(payload[6:]) != 255) {
							wornRefreshPending = true
							entryCombatRefreshPending = true
							wornFallbackAt = time.Now().Add(2500 * time.Millisecond)
						}
						if kind == 0 && (id == 30 || id == 23 && len(payload) >= 10 && binary.LittleEndian.Uint32(payload[6:]) == 255) {
							artifactSession.leaveTown()
						}
						if kind == 0 && id == 30 {
							// 副本每次切房间(NOTI30)客户端都会重置本地角色的 avatar 模型;
							// 需要重发 N1437(avatar 源位置)+N2 外观+装备详情+场景状态 op3。
							// 不再等客户端下一条请求(不操作就永远光着),N30 之后由主循环
							// 定时器在 400ms / 1.4s 主动补发。
							now := time.Now()
							dungeonWornRefreshPending = true
							dungeonReadyAt = now
							dungeonRefreshDue = []time.Time{now.Add(400 * time.Millisecond), now.Add(1200 * time.Millisecond), now.Add(2200 * time.Millisecond)}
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
						len(deferredBirth) == 0 && !normalGate && !selectorReturnPending && !landingPending &&
						nextDungeon == nil && (tutorialSession == nil || !tutorialSession.Active)
				}
				var materialRole int64
				var materialBalances characters.MaterialBalancesCN
				var materialInventory []characters.AccountInventoryItemCN
				refreshMaterials := func() error {
					if !cn56 || selected == nil {
						return nil
					}
					balances, err := store.SharedMaterialsCN(context.Background(), selected.ID)
					if err != nil {
						return err
					}
					inventory, err := store.AccountInventoryCN(context.Background(), selected.ID)
					if err != nil {
						return err
					}
					sameInventory := len(inventory) == len(materialInventory)
					if sameInventory {
						for i := range inventory {
							if inventory[i] != materialInventory[i] {
								sameInventory = false
								break
							}
						}
					}
					if selected.ID == materialRole && balances == materialBalances && sameInventory {
						return nil
					}
					if err = writePacket(0, 13, gamewire.SharedMaterialListCN(balances)); err != nil {
						return err
					}
					if err = writePacket(0, 13, gamewire.AccountInventoryListCN(inventory)); err != nil {
						return err
					}
					materialRole, materialBalances, materialInventory = selected.ID, balances, inventory
					return nil
				}
				send := func(kind byte, id uint16, payload []byte) error {
					mainList := cn56 && kind == 0 && (id == 13 || id == 14) && len(payload) >= 3 && payload[0] == 0
					if mainList && id == 14 && len(payload) == 3 && binary.LittleEndian.Uint16(payload[1:]) == 0 {
						return refreshMaterials()
					}
					if kind == 0 && id == 2 && selected != nil && medicineState.speedRole != 0 {
						payload = medicineState.detail(payload, selected.ID, medicineTown(), time.Now())
					}
					if err := writePacket(kind, id, payload); err != nil {
						return err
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
					dungeonRefreshDue = nil
					dungeonReadyAt = time.Time{}
				}
				clearSoloScene := func() {
					tutorialSession = nil
					normalGate, selectorReturnPending, dungeonWornRefreshPending = false, false, false
					dungeonRefreshDue = nil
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
					client := conquestClient{course: course, role: selected, town: townSession, key: gamewire.RaidKey(actor, byte(c.ServerID), byte(c.ChannelID)), names: itemNames,
						blocked: nextDungeon != nil || selectorReturnPending || landingPending || len(deferredBirth) > 0 ||
							tutorialSession != nil && tutorialSession.Active && tutorialSession != conquest.scene}
					if id == 12 || id == 2285 || id == 0 && conquest.phase == conquestCountdown {
						items, err := store.Items(context.Background(), selected.ID)
						if err != nil {
							return send(0, 12, entryNotice(actor, err)) == nil
						}
						selected.Fame, _ = roleFame567(store, selected.ID, items, selected.Level)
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
					if id == 2285 && course.rule.Content == 37 && len(packets) >= 2 {
						// C# order for Final Trial: start ack, entry counters
						// (N1726/N537), then the N2867 run snapshot.
						if !sendRaid(packets[:1]) {
							return false
						}
						loadConquestPanel(*selected, now)
						if !sendConquestPanel("run") {
							return false
						}
						return sendRaid(packets[1:])
					}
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
						activity.groupClear(conquest.run, true, false, selected.Fame, uint32(course.rule.Content))
						return sendCNAlarm()
					}
					return true
				}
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
						role.Fame, _ = roleFame567(store, role.ID, items, role.Level)
						selected.Fame, townSession.Role.Fame = role.Fame, role.Fame
					}
					legion.server, legion.channel = byte(c.ServerID), byte(c.ChannelID)
					var refreshQuests bool
					var seasonPackets []gamewire.RaidPacket
					ops := legionOps{
						gate: func() bool {
							scene := tutorialSession
							if run.content != 107 || run.stage != 0 || run.owner != role.ID || scene == nil || !scene.Active || !scene.Loaded || scene.Role != role.ID || !scene.Raid || scene.Dungeon.ID != 100005112 || scene.Room.ID != 100016816 || scene.PlayerDead() {
								return false
							}
							// The first Apocalypse room is a role-selection gate, not a boss.
							scene.RaidRoomCleared = true
							return true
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
							earned, err := run.settle(now, townSession, rule.Content, rule.Limit, rule.RewardPool(solo.legionRewards[rule.Content]))
							if err == nil && questSession != nil && questSession.Role.ID == role.ID {
								// The adventure and the quest each deduplicate by run key.
								// A weekly reward cap does not invalidate a real clear.
								refreshQuests, err = questSession.LegionCleared(rule.Content, rule.Difficulty, run.key)
							}
							if err == nil {
								activity.groupClear(run.key, false, true, role.Fame, uint32(rule.Content))
								event(map[string]any{"kind": "legion_settled", "difficulty": rule.Difficulty, "role": role.ID, "content": rule.Content, "reward": earned, "quest_progress": refreshQuests})
								if login567 {
									outcome, seasonErr := seasonRaidClear567(context.Background(), store, oathSeason, role, uint32(rule.Content), rule.Difficulty, run.key, time.Now())
									if seasonErr != nil {
										event(map[string]any{"kind": "season_legion_clear_error", "role": role.ID, "content": rule.Content, "error": seasonErr.Error()})
									} else if outcome.Applied {
										if notify, notifyErr := storedOathEntry567(store, oathSeason, role.Level); notifyErr != nil {
											event(map[string]any{"kind": "season_notify_error", "role": role.ID, "error": notifyErr.Error()})
										} else {
											seasonPackets = append(seasonPackets, notify...)
										}
										event(map[string]any{"kind": "season_legion_cleared", "role": role.ID, "content": outcome.SourceID, "difficulty": rule.Difficulty, "source_type": outcome.SourceType, "base": outcome.Base, "ratio": outcome.Ratio, "gain": outcome.Gain, "experience": outcome.Experience})
									}
								}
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
					if len(seasonPackets) > 0 {
						packets = append(packets, seasonPackets...)
					}
					if !sendRaid(packets) {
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
				resultReturnToTown := func(kind string) bool {
					// 按结果窗“返回城镇”(CMD72 {1,2,1},v70 用户实测可用)的既定推送把角色送回
					// 城镇落点:NOTI3 状态 + 落点(23/24)+ 任务状态刷新。调用方保证
					// selected/townSession/tutorialSession 非空。返回 false 表示连接已失效。
					if err := townSession.Validate(townSession.Position); err != nil {
						event(map[string]any{"kind": "result_return_rejected", "error": err.Error()})
						return true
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
				refreshWorn := func(reason string, extra map[string]any) bool {
					if selected == nil {
						return true
					}
					if repaired, repairErr := store.RepairAvatarLinks(context.Background(), selected.ID, avatarRuleFor(pvfEquipment)); repairErr != nil {
						event(map[string]any{"kind": "avatar_link_repair_error", "role": selected.ID, "error": repairErr.Error()})
					} else if repaired > 0 {
						event(map[string]any{"kind": "avatar_links_repaired", "role": selected.ID, "count": repaired, "reason": reason})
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
					// Build all body objects before NOTI14 re-registers the comparison
					// table. Its space-3 branch cannot create missing avatar slots.
					// Entering a dungeon resets the client's actor appearance. C#
					// Inventory.RefreshAsync sends avatar source positions (N1437),
					// then the N2 appearance frame (build appearance), then the N2
					// stats frame. Republishing only the stats body left the whole
					// avatar/equipment visual empty inside the instance (naked).
					if reason == "worn_refreshed_after_dungeon_room_ready" && cn56 && selected != nil {
						// 进副本后本地角色是按 1437(装扮部件→装扮栏格位)到装扮栏列表里
						// 取实际时装外观的;先把空间 1 列表重发一次,再发 1437 与 N2 外观,
						// 避免客户端在副本场景里拿不到装扮栏内的外观源。
						avatarBag := avatarInventorySnapshotCN(items)
						if send(avatarBag.Kind, avatarBag.ID, avatarBag.Body) != nil {
							return false
						}
						if pos := gamewire.AvatarSourcePositions(items, false); pos != nil && send(0, 1437, pos) != nil {
							return false
						}
						if basic, basicErr := gamewire.UserInfoBasic565WithEquipment(uint16(selected.ID), selected.Name, selected.Profession, selected.PackedGrowth(), selected.Level, items); basicErr != nil {
							event(map[string]any{"kind": "actor_appearance_refresh_error", "role": selected.ID, "reason": reason, "error": basicErr.Error()})
						} else if len(basic) > 0 {
							if send(0, 2, basic) != nil {
								return false
							}
							event(map[string]any{"kind": "actor_appearance_refreshed", "role": selected.ID, "reason": reason, "plain_bytes": len(basic)})
						}
					}
					forceDetail := reason == "worn_refreshed_after_dungeon_room_ready"
					if !refreshActorDetail(reason+"_actor_detail", items, selected.ID, forceDetail) {
						return false
					}
					// C# Cn115Inventory.BuildRefresh 在副本内会多带一帧 op3
					// (UserStateCn115.Scene: [1, actor, 1, 0...]),RefreshAsync 在
					// stats 帧之后立刻下发;客户端收到它才按"场景内"状态重新应用
					// 刚刷新的角色模型。之前漏了这一帧,进副本仍是裸体。
					if reason == "worn_refreshed_after_dungeon_room_ready" && cn56 && selected != nil && selected.ID > 0 && selected.ID <= 0xffff {
						if send(0, 3, gamewire.UserStateSceneCN(uint16(selected.ID))) != nil {
							return false
						}
						event(map[string]any{"kind": "dungeon_scene_state_restored", "role": selected.ID, "reason": reason})
					}
					// 逐行判定行尾:空间 3 里如果有**已装备的时装**(物品表类型 ≤ 11),
					// 那条行是 224 字节而不是 212(见 spaceRowsFor)。以前这里写死
					// ItemList(3,…) 的纯 212,身上带时装时会让客户端把后面那条记录的
					// 字节当成块长度读走。
					worn := spaceRowsFor(items, 3)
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
				explorerNotify := func(reason string) bool {
					if selected == nil || explorerState == nil || selected.ID <= 0 || selected.ID > 0xffff {
						return true
					}
					ctx := context.Background()
					roles, err := store.List(ctx)
					if err != nil {
						event(map[string]any{"kind": "explorer_notify_error", "reason": reason, "error": err.Error()})
						return true
					}
					q := gamewire.ExplorerQuery{Character: uint16(selected.ID), Mode: 0}
					overview, err := explorerState.Overview(ctx, store, *selected, roles, q, time.Now(), byte(c.ServerID), c.ChannelID)
					if err != nil {
						event(map[string]any{"kind": "explorer_notify_error", "reason": reason, "error": err.Error()})
						return true
					}
					if send(0, 1331, overview[1:]) != nil {
						return false
					}
					for book := uint32(0); book < 2; book++ {
						items, groups, err := store.ExplorerBook(ctx, book)
						if err != nil {
							event(map[string]any{"kind": "explorer_notify_error", "reason": reason, "error": err.Error()})
							return true
						}
						if send(0, 2425, gamewire.ExplorerBookState(book, items, groups)) != nil {
							return false
						}
					}
					event(map[string]any{"kind": "explorer_notify_sent", "reason": reason, "role": selected.ID})
					return true
				}
				handleExplorerQuery := func(plain []byte) bool {
					q, err := gamewire.DecodeExplorerQuery(plain)
					if err != nil || int64(q.Character) != selected.ID {
						event(map[string]any{"kind": "explorer_query_rejected", "request_hex": fmt.Sprintf("%x", plain), "error": fmt.Sprint(err)})
						return true
					}
					ctx := context.Background()
					roles, err := store.List(ctx)
					if err != nil {
						event(map[string]any{"kind": "explorer_query_error", "error": err.Error()})
						return true
					}
					if q.Mode == 2 {
						body, err := explorerState.Roster(ctx, store, roles, q, byte(c.ServerID), c.ChannelID)
						if err != nil {
							event(map[string]any{"kind": "explorer_query_error", "error": err.Error()})
							return true
						}
						if send(1, 1395, body) != nil {
							return false
						}
						for book := uint32(0); book < 2; book++ {
							items, groups, err := store.ExplorerBook(ctx, book)
							if err != nil {
								event(map[string]any{"kind": "explorer_books_error", "error": err.Error()})
								break
							}
							if send(0, 2425, gamewire.ExplorerBookState(book, items, groups)) != nil {
								return false
							}
						}
						event(map[string]any{"kind": "explorer_query_sent", "role": selected.ID, "mode": q.Mode, "plain_bytes": len(body)})
						return true
					}
					body, err := explorerState.Overview(ctx, store, *selected, roles, q, time.Now(), byte(c.ServerID), c.ChannelID)
					if err != nil {
						event(map[string]any{"kind": "explorer_query_error", "error": err.Error()})
						return true
					}
					if send(1, 1395, body) != nil {
						return false
					}
					event(map[string]any{"kind": "explorer_query_sent", "role": selected.ID, "mode": q.Mode, "plain_bytes": len(body)})
					return true
				}
				adventureNotify := func(reason string) bool {
					if selected == nil {
						return true
					}
					if login567 && explorerState != nil {
						return explorerNotify(reason)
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
					body, err := accountDisplayCN(context.Background(), store)
					if err == nil {
						err = send(0, 2820, body)
					}
					if err != nil {
						event(map[string]any{"kind": "display_restore_error", "error": err.Error()})
					}
					return err
				}
				restoreDungeonGuides := func(roleID int64) error {
					entries, err := store.ReadDungeonSettings(context.Background(), roleID)
					if err != nil {
						return err
					}
					wireEntries := make([]gamewire.DungeonSettingCN, len(entries))
					for i, e := range entries {
						wireEntries[i] = gamewire.DungeonSettingCN{Key: e.Key, Value: e.Value}
					}
					body, err := gamewire.DungeonGuidesRestoreCN(wireEntries)
					if err != nil {
						return err
					}
					options, err := store.ReadCharacterOptions(context.Background(), roleID)
					if err != nil {
						return err
					}
					groups := make([]gamewire.CharacterOptionGroupCN, 0, 3)
					for _, group := range []byte{18, 19, 20} {
						g := gamewire.CharacterOptionGroupCN{Group: group}
						for _, e := range options[group] {
							g.Entries = append(g.Entries, gamewire.DungeonSettingCN{Key: e.Key, Value: e.Value})
						}
						groups = append(groups, g)
					}
					// C# RestoreAsync 总是把 18/19/20 三个角色选项组追加进 2821,
					// 并把基础块版本号改为 4;缺这三组会让 56.7.15 客户端解析崩溃。
					body, err = gamewire.AppendCharacterOptionsCN(body, groups)
					if err != nil {
						return err
					}
					if err = send(0, 2821, body); err != nil {
						return err
					}
					event(map[string]any{"kind": "dungeon_guides_restored", "role": roleID, "entries": len(entries), "options": len(options)})
					return nil
				}
				restoreBuffSwap := func(role characters.Role) error {
					if buffSwap == nil {
						return nil
					}
					body, err := buffSwap.snapshot(context.Background(), store, role)
					if err != nil {
						return err
					}
					if err = send(0, gamewire.BuffSwapSnapshotOpcode, body); err != nil {
						return err
					}
					event(map[string]any{"kind": "buff_swap_restored", "role": role.ID, "bytes": len(body)})
					return nil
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
						items, err := store.Items(context.Background(), rows[index].ID)
						if err != nil {
							return err
						}
						rows[index].Worn = items
						rows[index].Fame, _ = roleFame567(store, rows[index].ID, items, rows[index].Level)
						rows[index].BlackDiamond = store.BlackDiamondActive(context.Background(), rows[index].ID)
						rows[index].PcRoom = store.PcRoomActive(context.Background(), rows[index].ID)
						if rows[index].BlackDiamond && uint32(rows[index].Fatigue)+uint32(characters.BlackDiamondBonus) <= 65535 {
							rows[index].Fatigue += characters.BlackDiamondBonus
						}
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
					if e = send(0, 2, payload); e != nil {
						return e
					}
					// 对照 C# Cn115BootstrapFlow:角色列表(roster mode2)发完后立刻用
					// 名单第一个角色作为 actor 推一次冒险团概览(NOTI1331),
					// 让选角界面的冒险团信息在未选角时就有数据。
					if login567 && explorerState != nil && len(rows) > 0 && rows[0].ID > 0 && rows[0].ID <= 0xffff {
						actor := rows[0]
						q := gamewire.ExplorerQuery{Character: uint16(actor.ID), Mode: 0}
						overview, err := explorerState.Overview(context.Background(), store, actor, rows, q, time.Now(), byte(c.ServerID), c.ChannelID)
						if err != nil {
							event(map[string]any{"kind": "explorer_roster_overview_error", "error": err.Error()})
						} else if e = send(0, 1331, overview[1:]); e != nil {
							return e
						}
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
					r.Privileges, _ = store.ShopContracts(context.Background(), r.ID)
					r.BlackDiamond = store.BlackDiamondActive(context.Background(), r.ID)
					r.PcRoom = store.PcRoomActive(context.Background(), r.ID)
					if r.BlackDiamond && uint32(r.Fatigue)+uint32(characters.BlackDiamondBonus) <= 65535 {
						r.Fatigue += characters.BlackDiamondBonus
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
					storyDigestLevel, err := store.StoryDigestLevel(context.Background(), r.ID)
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
						if err := store.ReconcileSharedMaterialsCN(context.Background(), r.ID); err != nil {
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
					if repaired, repairErr := store.RepairAvatarLinks(context.Background(), r.ID, avatarRuleFor(pvfEquipment)); repairErr != nil {
						event(map[string]any{"kind": "avatar_link_repair_error", "role": r.ID, "error": repairErr.Error()})
					} else if repaired > 0 {
						event(map[string]any{"kind": "avatar_links_repaired", "role": r.ID, "count": repaired})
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
					r.Fame, unresolved = roleFame567(store, r.ID, items, r.Level)
					event(map[string]any{"kind": "equipment_fame", "role": r.ID, "fame": r.Fame, "unresolved": unresolved})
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
							plan[i].Body, err = gamewire.AttachActorBasic565Equipment(plan[i].Body, items)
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
					} else if dnlIsHomeTown(position.Town) {
						// 家园城镇 136/150 属于临时场景:登录时不能直接落在那里,
						// 否则客户端只加载基础地图(无 NPC / 冒险团名 / 个人布局)。
						// 与 C# Cn115DungeonLife.LoginTown 一致,登录统一回到赛丽亚旅馆 38/1,
						// 并纠正存档位置,否则从赛丽亚旅馆出门时仍按旧存档被送回家园。
						// 保留进入家园前的返回锚点,让旅馆出门回到原来的普通城镇。
						redirect := dnlLoginFallbackPosition
						if position.Return != nil && !dnlIsHomeTown(position.Return.Town) {
							anchor := *position.Return
							redirect.Return = &anchor
						}
						position = redirect
						if err = store.SavePosition(context.Background(), r.ID, starter.Source.Checksum, position); err != nil {
							event(map[string]any{"kind": "home_login_redirect_save_error", "role": r.ID, "error": err.Error()})
							return false
						}
						event(map[string]any{"kind": "home_login_redirected", "role": r.ID, "town": position.Town, "area": position.Area, "x": position.X, "y": position.Y})
					} else if cn567 && position.Town == catalog.Destiny3Town {
						// An imported save can predate removal of the event town.
						position = rehome567(position, characters.Position{Town: route.Town, Area: route.Area, X: route.X, Y: route.Y})
					}
					townSession = &world.Session{Catalog: &wc, Store: store, Role: r, Position: position}
					if raids.enabled(c.Type) {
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
					questSession = &quest.Session{ExpertJobs: &experts, Dungeons: &questDungeons, Catalog: &qc, Gameplay: &gameplay, Starter: &starter, Store: store, Role: r, World: townSession}
					deferredBirth = nil
					if state.BirthStage == "pending" {
						plan, deferredBirth, err = splitBirthEntry(plan, r, state, starter, hotbar)
						if err != nil {
							event(map[string]any{"kind": "birth_entry_error", "error": err.Error()})
							return false
						}
					}
					selected = &r
					materialRole = 0 // same-role re-entry also rebuilds the client inventory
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
						plan, err = withVaultsCN(store, r.ID, plan)
						if err != nil {
							event(map[string]any{"kind": "vault_restore_error", "error": err.Error()})
							return false
						}
					}
					entryPlanSent := 0
					keyboardSent := false
					for _, p := range plan {
						if *skipAreaBinding && p.Name == "area_actor_binding" {
							event(map[string]any{"kind": "entry_packet_skipped", "name": p.Name, "command": p.ID, "reason": "diagnostic_skip_area_binding"})
							continue
						}
						if login567 && p.Name == "actor_basic" && *entryLimit == 0 {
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
							// 与 C# Cn115SelectCharacterHandler 顺序一致:先 2821 角色设置
							// (含 18/19/20 选项组),再 2822 快捷键,最后才是 124。
							if err := restoreDungeonGuides(r.ID); err != nil {
								event(map[string]any{"kind": "dungeon_guides_restore_error", "role": r.ID, "error": err.Error()})
								return false
							}
							if err := restoreBuffSwap(r); err != nil {
								event(map[string]any{"kind": "buff_swap_restore_error", "role": r.ID, "error": err.Error()})
								return false
							}
							if err := compatRestoreSnapshots(store, r, send, event, cn115Cats); err != nil {
								event(map[string]any{"kind": "compat_restore_error", "role": r.ID, "error": err.Error()})
								return false
							}
							if err := restoreHotkeysCN(context.Background(), store, r.ID, send); err != nil {
								event(map[string]any{"kind": "hotkeys_restore_error", "role": r.ID, "error": err.Error()})
							}
							keyboardSent = true
						}
						if err = send(p.Kind, p.ID, p.Body); err != nil {
							return false
						}
						os.WriteFile(filepath.Join(*out, fmt.Sprintf("%s-entry-%s.bin", base, p.Name)), p.Body, 0600)
						event(map[string]any{"kind": "entry_packet_sent", "name": p.Name, "plain_bytes": len(p.Body), "command": p.ID})
						if p.Kind == 0 && p.ID == 124 && *entryLimit == 0 && !refreshSeon(r) {
							return false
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
					if cn56 && dnlSelectEntryEnabled && state.BirthStage == "complete" && position.Town == 38 && *entryLimit == 0 {
						// 选角阶段 23/24 之后紧接家园初始化包(对照 C#
						// Cn115SelectCharacterHandler.SendVillageEntryAtSelectAsync):
						// 客户端在建城镇场景前消费 DNL 状态,首次登录即显示家园布局/NPC/主题。
						entryEnv := dnlEntryEnv(store, &r, send, event)
						if err = dnlSendVillageEntry(entryEnv); err != nil {
							event(map[string]any{"kind": "dnl_select_entry_error", "role": r.ID, "error": err.Error()})
							return false
						}
						event(map[string]any{"kind": "dnl_select_entry_sent", "role": r.ID, "town": position.Town})
					}
					if *entryLimit == 0 && selected != nil {
						// 城镇初始化收尾后同步称号成就(345)并补发第 5 页心情(1545),
						// 对照 C# ResendMoodAfterTitleSyncAsync(称号簿同步之后补发)。
						moodEnv := compatOpEnv{store: store, role: &r, send: send, event: event}
						if err = sendMoodAndTitleSync(moodEnv); err != nil {
							event(map[string]any{"kind": "mood_title_sync_error", "role": r.ID, "error": err.Error()})
							return false
						}
						event(map[string]any{"kind": "mood_title_sync_sent", "role": r.ID, "quests": titleEmotionRewards.Count()})
						// 成就登录同步(C# Cn115Achievements.LoginAsync):推一次 N2168 完整快照。
						_ = sendAchievementLoginSync(moodEnv)
					}
					if !sendConquestPanel("entry") {
						return false
					}
					if cn56 && !keyboardSent && *entryLimit == 0 {
						if err := restoreDungeonGuides(r.ID); err != nil {
							event(map[string]any{"kind": "dungeon_guides_restore_error", "role": r.ID, "error": err.Error()})
							return false
						}
						if err := restoreBuffSwap(r); err != nil {
							event(map[string]any{"kind": "buff_swap_restore_error", "role": r.ID, "error": err.Error()})
							return false
						}
						if err := compatRestoreSnapshots(store, r, send, event, cn115Cats); err != nil {
							event(map[string]any{"kind": "compat_restore_error", "role": r.ID, "error": err.Error()})
							return false
						}
						if err := restoreHotkeysCN(context.Background(), store, r.ID, send); err != nil {
							event(map[string]any{"kind": "hotkeys_restore_error", "role": r.ID, "error": err.Error()})
						}
					}
					if armory != nil && (!sendArmory(r.ID, items) || !sendOath(r.ID, nil)) {
						return false
					}
					// Restore the saved expert module after the actor exists.
					expertState, expertErr := store.ExpertJob(context.Background(), r.ID)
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
					event(map[string]any{"kind": "character_selected", "id": r.ID, "profession": r.Profession, "skills": len(state.Skills), "skill_tree_rows": [2]int{len(nextSkillTrees[0]), len(nextSkillTrees[1])}, "tutorial_graduated": tutorialSession != nil && tutorialSession.Graduated, "world_entry_complete": false})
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
								frames, frameErr := odysseyFrameSnapshot(store, r.ID)
								if frameErr != nil {
									activity.report("odyssey-frame", frameErr)
								}
								for _, p := range frames {
									if send(p.Kind, p.ID, p.Body) != nil {
										return false
									}
								}
								savedFonts, err := fonts567.snapshot(store, r.ID)
								if err != nil {
									activity.report("font-snapshot", err)
								}
								for _, p := range savedFonts {
									if send(p.Kind, p.ID, p.Body) != nil {
										return false
									}
								}
							}
						}
					}
					if cn56 {
						// The cube contract snapshot (889) is processed the moment it
						// arrives at selection. The shared cube list (space 36) must
						// already be on the client then, otherwise the client sees a
						// zero cube balance and prompts "小晶块已全部用完" on every
						// login until the later inventory refresh arrives.
						if err := refreshMaterials(); err != nil {
							event(map[string]any{"kind": "shared_materials_restore_error", "error": err.Error()})
							return false
						}
						if err := sendShopContracts(store, r.ID, send); err != nil {
							event(map[string]any{"kind": "contract_restore_error", "error": err.Error()})
							return false
						}
						selection, cubeErr := sendCubeContractSnapshot(store, r.ID, send)
						if cubeErr != nil {
							event(map[string]any{"kind": "contract_restore_error", "error": cubeErr.Error()})
							return false
						}
						event(map[string]any{"kind": "cube_contract_snapshot_sent", "role": r.ID, "selection": selection})
						if emblemCat567 != nil {
							notifyEnv := compatOpEnv{store: store, role: &r, send: send, event: event, emblemCat: emblemCat567, resonanceCat: resonanceCat567}
							if err := sendEmblemProgress567(notifyEnv, r.ID); err != nil {
								event(map[string]any{"kind": "emblem_progress_send_error", "error": err.Error()})
							}
							if resonanceCat567 != nil {
								if err := sendSymbolBoard567(notifyEnv, symbolBoard567(notifyEnv, r.ID)); err != nil {
									event(map[string]any{"kind": "symbol_board_send_error", "error": err.Error()})
								}
							}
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
					// RaidVoteCn115.EncodeCharacterReady, once per selection, after
					// the character has been placed in the special channel town.
					if cn56 && raid.rule.Raid != 0 && raids.enabled(c.Type) && townSession != nil && townSession.Transient && raids.allowTown(c.Type, townSession.Position.Town) {
						if send(0, 1220, []byte{0}) != nil {
							return false
						}
						event(map[string]any{"kind": "raid_character_ready", "channel_type": c.Type, "raid": raid.rule.Raid, "role": r.ID, "area": townSession.Position.Area})
					}
					if course != nil && raids.enabled(c.Type) && townSession != nil && townSession.Transient {
						client := conquestClient{course: course, role: selected, town: townSession, key: gamewire.RaidKey(uint16(r.ID), byte(c.ServerID), byte(c.ChannelID)), names: itemNames}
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
					if cn56 && course == nil && raid.rule.Raid == 0 && raids.enabled(c.Type) && townSession != nil && townSession.Transient && raids.allowTown(c.Type, townSession.Position.Town) {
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
					wasOdyssey := login567 && tutorialSession.Odyssey
					wasDestiny := destiny.owns(tutorialSession, selected.ID)
					wasTrial := destiny3Config != nil && inDestiny3(tutorialSession, selected.ID)
					wasDead := tutorialSession.PlayerDead()
					returnPackets, returnErr := normalReturnPackets(tutorialSession, townSession)
					if returnErr != nil {
						event(map[string]any{"kind": "dungeon_return_rejected", "role": selected.ID, "error": returnErr.Error()})
						return true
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
					for _, p := range returnPackets {
						if send(p.Kind, p.ID, p.Body) != nil {
							return false
						}
					}
					if questSession != nil {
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
					if wasTrial && !refreshDestiny3Actor(store, selected.ID, "destiny3_combat_restored", refreshActorDetail, event) {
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
						next, packets, err := run.advance(time.Now(), &raid, townSession, tutorialSession, solo.raidPool(raid.roster))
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
							clearSoloScene()
							event(map[string]any{"kind": "raid_settled", "difficulty": difficulty, "role": selected.ID, "raid": id})
							if login567 {
								seasonDiff := seasonRaidDifficulty567(difficulty)
								outcome, seasonErr := seasonRaidClear567(context.Background(), store, oathSeason, *selected, uint32(id), seasonDiff, raidKey, time.Now())
								if seasonErr != nil {
									event(map[string]any{"kind": "season_raid_clear_error", "role": selected.ID, "raid": id, "error": seasonErr.Error()})
								} else if outcome.Applied {
									seasonPackets, notifyErr := storedOathEntry567(store, oathSeason, selected.Level)
									if notifyErr != nil {
										event(map[string]any{"kind": "season_notify_error", "role": selected.ID, "error": notifyErr.Error()})
									} else {
										packets = append(packets, seasonPackets...)
									}
									event(map[string]any{"kind": "season_raid_cleared", "role": selected.ID, "raid": outcome.SourceID, "difficulty": seasonDiff, "source_type": outcome.SourceType, "base": outcome.Base, "ratio": outcome.Ratio, "gain": outcome.Gain, "experience": outcome.Experience})
								}
							}
						} else {
							installRaidScene(next)
							event(map[string]any{"kind": "raid_advanced", "difficulty": difficulty, "role": selected.ID, "raid": id, "stage": run.stage, "dungeon": next.Dungeon.ID, "map": next.Room.ID})
						}
						if !sendRaid(packets) || next == nil && !raid.atCamp && !sendCNAlarm() {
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
						selected.Fame, _ = roleFame567(store, selected.ID, items, selected.Level)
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
					deadline := autoCardAt
					var panelAt time.Time
					if selected != nil && canSyncConquests(*selected) && weekly.owner == selected.ID {
						panelAt = weekly.until
					}
					var dnlRefreshNext time.Time
					if len(dnlRefreshDue) > 0 {
						dnlRefreshNext = dnlRefreshDue[0]
					}
					var dungeonNext time.Time
					if len(dungeonRefreshDue) > 0 {
						dungeonNext = dungeonRefreshDue[0]
					}
					for _, at := range []time.Time{nextDungeonAt, wornFallbackAt, dungeonNext, avatarRowsAt, raid.readyAt, deathAt, run.nextAt, legion.readyAt, conquest.timer(), medicineState.until, panelAt, corridor.deadline(), dnlRefreshNext} {
						if !at.IsZero() && (deadline.IsZero() || at.Before(deadline)) {
							deadline = at
						}
					}
					conn.SetReadDeadline(deadline)
					frame, e := frames.Read(conn)
					if e != nil {
						if ne, ok := e.(net.Error); ok && ne.Timeout() {
							if at := corridor.deadline(); !at.IsZero() && !time.Now().Before(at) {
								continue
							}
							if !panelAt.IsZero() && !time.Now().Before(panelAt) {
								continue
							}
							if !medicineState.until.IsZero() && !time.Now().Before(medicineState.until) {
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
						if ne, ok := e.(net.Error); ok && ne.Timeout() && len(dungeonRefreshDue) > 0 && !time.Now().Before(dungeonRefreshDue[0]) {
							// 房间就绪(NOTI30)后主动补发外观:客户端切房间时已把本地角色
							// 重置成裸模,不能等玩家操作(第一条请求)才恢复。
							dungeonRefreshDue = dungeonRefreshDue[1:]
							if selected != nil && tutorialSession != nil && tutorialSession.Loaded && dungeonWornRefreshPending {
								if len(dungeonRefreshDue) == 0 {
									dungeonWornRefreshPending = false
									dungeonReadyAt = time.Time{}
								}
								if !refreshWorn("worn_refreshed_after_dungeon_room_ready", map[string]any{"trigger": "noti30_timer", "map": tutorialSession.Room.ID}) {
									return
								}
							}
							continue
						}
						if ne, ok := e.(net.Error); ok && ne.Timeout() && !wornFallbackAt.IsZero() && !time.Now().Before(wornFallbackAt) {
							wornFallbackAt = time.Time{}
							if wornRefreshPending && len(deferredBirth) == 0 && selected != nil && townSession != nil {
								if !refreshWorn("worn_refreshed_after_entry_timer", map[string]any{"position": townSession.Position, "delay_ms": 2500}) {
									return
								}
								if cn567 && activity.role == selected.ID {
									activity.pushPasses567(time.Now(), selected.FatigueUsed)
									if emblemCat567 != nil {
										notifyEnv := compatOpEnv{store: store, role: selected, send: send, event: event, emblemCat: emblemCat567, resonanceCat: resonanceCat567}
										_ = sendEmblemProgress567(notifyEnv, selected.ID)
										if resonanceCat567 != nil {
											_ = sendSymbolBoard567(notifyEnv, symbolBoard567(notifyEnv, selected.ID))
										}
									}
								}
							}
							continue
						}
						if ne, ok := e.(net.Error); ok && ne.Timeout() && len(dnlRefreshDue) > 0 && !time.Now().Before(dnlRefreshDue[0]) {
							// C# ScheduleDnlOwnTownDeferredRefreshes: 切图进家园后 2.5/6/11s
							// 依次补发 OwnTown(2081)+农田(2082);离开家园或切了别的图就丢弃。
							dnlRefreshDue = dnlRefreshDue[1:]
							if selected != nil && townSession != nil && dnlIsHomeTown(townSession.Position.Town) && dnlEntryTown == townSession.Position.Town {
								entryEnv := dnlEntryEnv(store, selected, send, event)
								if entryErr := dnlSendVillageRefresh(entryEnv); entryErr != nil {
									event(map[string]any{"kind": "dnl_town_deferred_error", "role": selected.ID, "error": entryErr.Error()})
									return
								}
								event(map[string]any{"kind": "dnl_town_deferred_refresh", "role": selected.ID, "town": townSession.Position.Town})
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
					if frame.Kind == 1 {
						cenv := compatOpEnv{store: store, role: selected, send: send, event: event, plain: plain, raw: frame.Raw, op: frame.ID, cube: compatCubeCatalog, favor: compatFavorCatalog, awakening: compatAwakeningCatalog, gear: pvfEquipment, cats: cn115Cats, tickets: upgradeTickets, emblemCat: emblemCat567, avatarDisj: avatarDisj567, avatarRecast: avatarRecast567, inheritCat: inheritCat567, resonanceCat: resonanceCat567, refreshActorDetail: refreshActorDetail, mailAlarm: sendCNAlarm}
						cenv.itemInfo = func(template uint32) (string, bool, uint32, bool) {
							def, ok := gameplay.Items[template]
							if !ok {
								return "", false, 0, false
							}
							return def.Kind, def.Stackable, def.StackLimit, true
						}
						cenv.inTown = func() bool {
							return townSession != nil && !townSession.Transient && len(deferredBirth) == 0 && !normalGate &&
								nextDungeon == nil && (tutorialSession == nil || !tutorialSession.Active)
						}
						if len(frame.Raw) >= 13 {
							cenv.seq = binary.LittleEndian.Uint16(frame.Raw[11:13])
						}
						if handled, nerr := cn115OpsDispatch(cenv); handled {
							if nerr != nil {
								event(map[string]any{"kind": "cn115_reply_error", "command": frame.ID, "error": nerr.Error()})
								return
							}
							continue
						}
						handled, cerr := compatOpsDispatch(cenv)
						if handled {
							if cerr != nil {
								event(map[string]any{"kind": "compat_reply_error", "command": frame.ID, "error": cerr.Error()})
								return
							}
							continue
						}
					}
					if activities != nil && selected != nil && frame.Kind == 1 && (frame.ID == 17 || frame.ID == 680 || frame.ID == 681) {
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
					if logged && selected != nil && frame.Kind == 1 && frame.ID == 1774 {
						hidden, err := gamewire.ParseOculusImageCN(plain)
						var ok bool
						if err == nil {
							ok, err = store.SetOculusGuideHidden(context.Background(), selected.ID, hidden)
						}
						if err != nil || !ok {
							event(map[string]any{"kind": "oculus_guide_rejected", "role": selected.ID, "error": fmt.Sprint(err), "request_hex": fmt.Sprintf("%x", plain)})
							continue
						}
						if send(1, 1774, []byte{1}) != nil {
							return
						}
						event(map[string]any{"kind": "oculus_guide_saved", "role": selected.ID, "hidden": hidden})
						continue
					}
					if cn56 && logged && frame.Kind == 1 && frame.ID == 2377 && len(plain) >= 3 && plain[1] == 0 && plain[2] >= 18 && plain[2] <= 20 {
						if selected == nil {
							continue
						}
						group, entries, err := gamewire.ParseCharacterOptionsCN(plain)
						if err != nil {
							event(map[string]any{"kind": "character_options_rejected", "role": selected.ID, "error": err.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							continue
						}
						saved := make([]characters.DungeonSetting, len(entries))
						for i, e := range entries {
							saved[i] = characters.DungeonSetting{Key: e.Key, Value: e.Value}
						}
						ok, saveErr := store.SaveCharacterOptions(context.Background(), selected.ID, group, saved)
						if saveErr != nil || !ok {
							event(map[string]any{"kind": "character_options_save_error", "role": selected.ID, "group": group, "error": fmt.Sprint(saveErr), "saved": ok})
							continue
						}
						event(map[string]any{"kind": "character_options_saved", "role": selected.ID, "group": group, "count": len(entries)})
						continue
					}
					if cn56 && logged && frame.Kind == 1 && frame.ID == 2377 && len(plain) >= 3 && plain[1] == 0 && plain[2] == 5 {
						if selected == nil {
							continue
						}
						entries, err := gamewire.ParseDungeonGuideSettingsCN(plain)
						if err != nil {
							event(map[string]any{"kind": "dungeon_guides_rejected", "error": err.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							continue
						}
						saved := make([]characters.DungeonSetting, len(entries))
						for i, e := range entries {
							saved[i] = characters.DungeonSetting{Key: e.Key, Value: e.Value}
						}
						ok, saveErr := store.SaveDungeonSettings(context.Background(), selected.ID, saved)
						if saveErr != nil || !ok {
							event(map[string]any{"kind": "dungeon_guides_save_error", "error": fmt.Sprint(saveErr), "saved": ok})
							continue
						}
						reply, err := gamewire.DungeonGuidesSavedCN(plain)
						if err != nil {
							event(map[string]any{"kind": "dungeon_guides_reply_error", "error": err.Error()})
							continue
						}
						if send(1, 2377, reply) != nil {
							return
						}
						event(map[string]any{"kind": "dungeon_guides_saved", "role": selected.ID, "count": len(entries)})
						continue
					}
					if login567 && logged && selected != nil && frame.Kind == 1 && frame.ID == 2416 && (len(plain) == 5 || len(plain) == 8) {
						stage := binary.LittleEndian.Uint32(plain[1:5])
						reward, found := oathSeason.LevelReward(stage)
						if !found || selected.Level < oathSeason.MinimumLevel() {
							event(map[string]any{"kind": "season_stage_rejected", "role": selected.ID, "stage": stage, "found": found})
							continue
						}
						kind, stackable, stackLimit, _, infoOK := "", false, uint32(0), uint16(0), false
						if explorerState != nil {
							kind, stackable, stackLimit, _, infoOK = explorerState.itemInfo(reward.Item)
						}
						if !infoOK || !stackable {
							event(map[string]any{"kind": "season_stage_rejected", "role": selected.ID, "stage": stage, "error": "missing stackable reward item"})
							continue
						}
						status, err := store.SeasonClaimStage(context.Background(), selected.ID, oathSeason, reward, kind, stackLimit)
						if err != nil || status != "applied" {
							event(map[string]any{"kind": "season_stage_rejected", "role": selected.ID, "stage": stage, "status": status, "error": fmt.Sprint(err)})
							continue
						}
						items, itemsErr := store.Items(context.Background(), selected.ID)
						gold, goldErr := store.Gold(context.Background(), selected.ID)
						if itemsErr != nil || goldErr != nil {
							event(map[string]any{"kind": "season_stage_error", "error": fmt.Sprint(itemsErr, goldErr)})
							continue
						}
						if send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
							return
						}
						packets, seasonErr := storedOathEntry567(store, oathSeason, selected.Level)
						if seasonErr != nil {
							event(map[string]any{"kind": "season_state_error", "error": seasonErr.Error()})
							continue
						}
						for _, pkt := range packets {
							if send(pkt.Kind, pkt.ID, pkt.Body) != nil {
								return
							}
						}
						event(map[string]any{"kind": "season_stage_claimed", "role": selected.ID, "stage": stage, "item": reward.Item, "count": reward.Count})
						continue
					}
					if login567 && logged && selected != nil && frame.Kind == 1 && frame.ID == 2405 && (len(plain) == 5 || len(plain) == 8) {
						equipment := oathSeason.OathEquipment()
						index := int(plain[4])
						if index >= len(equipment) || selected.Level < oathSeason.MinimumLevel() {
							event(map[string]any{"kind": "season_oath_rejected", "role": selected.ID, "index": index})
							continue
						}
						item := equipment[index]
						_, stackable, _, durability, infoOK := uint32(0), false, uint32(0), uint16(0), false
						if explorerState != nil {
							_, stackable, _, durability, infoOK = explorerState.itemInfo(item)
						}
						if !infoOK || stackable {
							event(map[string]any{"kind": "season_oath_rejected", "role": selected.ID, "item": item, "error": "missing oath equipment item"})
							continue
						}
						status, err := store.SeasonAcquireOath(context.Background(), selected.ID, oathSeason, item, durability, []byte(selected.Name), time.Now().Unix())
						if err != nil || status != "applied" {
							event(map[string]any{"kind": "season_oath_rejected", "role": selected.ID, "index": index, "item": item, "status": status, "error": fmt.Sprint(err)})
							continue
						}
						items, itemsErr := store.Items(context.Background(), selected.ID)
						gold, goldErr := store.Gold(context.Background(), selected.ID)
						if itemsErr != nil || goldErr != nil {
							event(map[string]any{"kind": "season_oath_error", "error": fmt.Sprint(itemsErr, goldErr)})
							continue
						}
						if send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
							return
						}
						packets, seasonErr := storedOathEntry567(store, oathSeason, selected.Level)
						if seasonErr != nil {
							event(map[string]any{"kind": "season_state_error", "error": seasonErr.Error()})
							continue
						}
						for _, pkt := range packets {
							if send(pkt.Kind, pkt.ID, pkt.Body) != nil {
								return
							}
						}
						event(map[string]any{"kind": "season_oath_acquired", "role": selected.ID, "index": index, "item": item})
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
							tutorialSession = next
							next.Gameplay, next.RandomOptions = &gameplay, &randomOptions
							normalGate, selectorReturnPending, dungeonWornRefreshPending = true, false, false
							lastExit = recentDungeonExit{}
							if destiny3Config != nil {
								trial = destiny3Config.start(next, time.Now())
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
								if len(plain) >= 2 && len(plain) <= 16 && (send(1, 72, []byte{1, plain[0], plain[1]}) != nil || !returnNormal("destiny3_exit")) {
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
					if selected != nil && townSession != nil && frame.Kind == 1 && course != nil && raids.enabled(c.Type) && conquest.handles(frame.ID, plain) {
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
								role.Fame, _ = roleFame567(store, role.ID, items, role.Level)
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
							if !adventureNotify("after_town_activation") {
								return
							}
						}
						if frame.ID == 36 {
							r, e := gamewire.DecodeAreaChange(plain)
							if e == nil && townSession.Transient && !normalGate && nextDungeon == nil && raids.arrivalReport(c.Type, townSession.Position, r) {
								if r.Flag == 0 && send(1, 36, []byte{1}) != nil {
									return
								}
								event(map[string]any{"kind": "raid_arrival_confirmed", "role": selected.ID, "channel_type": c.Type, "town": r.Town, "area": r.Area})
								continue
							}
							if e == nil && !r.IsCurrentAreaSentinel() && (!raids.allowTown(c.Type, r.Town) || !course.areaAllowed(&conquest, r.Area) ||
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
						for _, p := range packets {
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
							event(map[string]any{"kind": p.Name, "command": p.ID, "position": townSession.Position})
						}
						if cn56 && dnlLiveEntryEnabled && !townSession.Transient && len(deferredBirth) == 0 && (tutorialSession == nil || !tutorialSession.Active) {
							// 家园城镇入口(对照 C# Cn115QuestAdventure op36 切图 / op35 场景就绪):
							//   - 切图落在 38/136/150:23/24 之后按 SendVillageEntryCoreAsync 默认掩码下发初始化包;
							//   - 切图落在家园城镇(非 38)后按 ScheduleDnlOwnTownDeferredRefreshes 排 2.5/6/11s 补发;
							//   - op35(C35,城镇加载完成心跳)在家园内:距上次补发 >=1.5s 时重发布局+农田(2081+2082),
							//     首次未标记就绪则走完整初始化。
							entryEnv := dnlEntryEnv(store, selected, send, event)
							if frame.ID == 36 {
								areaReq, areaErr := gamewire.DecodeAreaChange(plain)
								if areaErr == nil {
									if (dnlIsHomeTown(areaReq.Town) || areaReq.Town == 38) &&
										townSession.Position.Town == areaReq.Town && townSession.Position.Area == areaReq.Area {
										if entryErr := dnlSendVillageEntry(entryEnv); entryErr != nil {
											event(map[string]any{"kind": "dnl_town_entry_error", "role": selected.ID, "town": areaReq.Town, "error": entryErr.Error()})
											return
										}
										dnlEntryTown = areaReq.Town
										dnlEntryC35At = time.Time{}
										if dnlIsHomeTown(areaReq.Town) {
											now := time.Now()
											dnlRefreshDue = []time.Time{now.Add(2500 * time.Millisecond), now.Add(6000 * time.Millisecond), now.Add(11000 * time.Millisecond)}
										} else {
											dnlRefreshDue = nil
										}
										event(map[string]any{"kind": "dnl_town_entry_sent", "role": selected.ID, "town": areaReq.Town, "area": areaReq.Area})
									} else {
										dnlEntryTown = 0
										dnlEntryC35At = time.Time{}
										dnlRefreshDue = nil
									}
								}
							} else if dnlIsHomeTown(townSession.Position.Town) {
								if dnlEntryTown == townSession.Position.Town {
									if dnlEntryC35At.IsZero() || time.Since(dnlEntryC35At) >= 1500*time.Millisecond {
										if entryErr := dnlSendVillageRefresh(entryEnv); entryErr != nil {
											event(map[string]any{"kind": "dnl_town_ready_error", "role": selected.ID, "error": entryErr.Error()})
											return
										}
										dnlEntryC35At = time.Now()
										event(map[string]any{"kind": "dnl_town_ready_refresh", "role": selected.ID, "town": townSession.Position.Town})
									}
								} else {
									if entryErr := dnlSendVillageEntry(entryEnv); entryErr != nil {
										event(map[string]any{"kind": "dnl_town_entry_error", "role": selected.ID, "error": entryErr.Error()})
										return
									}
									dnlEntryTown = townSession.Position.Town
									dnlEntryC35At = time.Time{}
									now := time.Now()
									dnlRefreshDue = []time.Time{now.Add(2500 * time.Millisecond), now.Add(6000 * time.Millisecond), now.Add(11000 * time.Millisecond)}
									event(map[string]any{"kind": "dnl_town_entry_sent", "role": selected.ID, "town": townSession.Position.Town, "area": townSession.Position.Area})
								}
							}
						}
						if login567 && frame.ID == 36 && play.firstGate(townSession) && !arrive567() {
							return
						}
						if questSession != nil {
							if err = questSession.SettlePosition(); err != nil {
								event(map[string]any{"kind": "quest_position_error", "error": err.Error()})
							}
						}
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
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
							event(map[string]any{"kind": p.Name, "command": p.ID, "plain_bytes": len(p.Body)})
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
					if selected != nil && townSession != nil && frame.ID == 15 && len(plain) == 8 && (binary.LittleEndian.Uint32(plain) == 0 || login567 && selected.Mode == characters.CharacterModeOdyssey && odyssey.Rules.IsOdysseyDungeon(binary.LittleEndian.Uint32(plain))) {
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
						normalGate = true
						selectorReturnPending = false
						lastExit = recentDungeonExit{}
						if send(1, 15, []byte{1}) != nil || send(0, 27, make([]byte, 45)) != nil ||
							selected.ID <= 0 || selected.ID > 0xffff || send(0, 3, gamewire.UserStateDungeonCN(uint16(selected.ID))) != nil {
							return
						}
						event(map[string]any{"kind": "normal_dungeon_gate_prepared"})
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
						} else if seon {
							chosen, chooseErr = selectSeonNormal(store, selected.ID, questDungeons, plain, townSession, questSession.Role.Level, qs)
						} else {
							chosen, chooseErr = chooseStoryMaze(questDungeons, plain, accepted, questSession.Role.Level)
						}
						if chooseErr != nil {
							event(map[string]any{"kind": "quest_dungeon_rejected", "dungeon": id, "reason": chooseErr.Error()})
							if send(1, 16, []byte{0, 4, 0}) != nil || ((seon || orderDungeonID(id) || id == catalog.PrimevalRoadDungeonID) && send(0, 12, entryNotice(uint16(selected.ID), chooseErr)) != nil) {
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
					if selected != nil && frame.Kind == 1 && (frame.ID == 40 || frame.ID == 41) {
						seq := binary.LittleEndian.Uint16(frame.Raw[11:13])
						var packets []tutorial.Packet
						var lifeErr error
						wasDead := tutorialSession.PlayerDead()
						if tutorialSession == nil || tutorialSession.Role != selected.ID {
							lifeErr = fmt.Errorf("life request outside selected dungeon")
						} else {
							packets, lifeErr = tutorialSession.HandleLife(frame.ID, seq, plain)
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
					if selected != nil && login567 && explorerState != nil && frame.ID == 1406 {
						// C# Cn110ExplorerWireReplayR144.Purchase:按包序列号绑定稳定
						// 操作键,重放同一请求时沿用原键,同一序列号换请求则换新键。
						operation, keyErr := explorerReplayKey(context.Background(), store, selected.ID, explorerReplayPurchase, frameSequence(frame.Raw), plain)
						if keyErr != nil {
							// C# 抛 InvalidOperationException 后由 handler 捕获并回
							// PurchaseReply(false, 3),不静默丢弃。
							if send(1, 1406, gamewire.ExplorerPurchaseReply(false, 3)) != nil {
								return
							}
							event(map[string]any{"kind": "explorer_purchase_replay_rejected", "error": keyErr.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							continue
						}
						body, success, err := explorerState.Purchase(context.Background(), store, *selected, plain, operation, time.Now())
						if err != nil {
							event(map[string]any{"kind": "explorer_purchase_rejected", "error": err.Error(), "request_hex": fmt.Sprintf("%x", plain)})
							continue
						}
						if success {
							// C# Cn115ExplorerClubHandler:成功后先 inventory.SendBagsAsync
							// 推背包快照,再 club.SendSnapshotAsync 推 1331。
							items, ierr := store.Items(context.Background(), selected.ID)
							gold, gerr := store.Gold(context.Background(), selected.ID)
							if ierr == nil && gerr == nil {
								if send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
									return
								}
							}
							if !explorerNotify("after_purchase") {
								return
							}
						}
						if body != nil && send(1, 1406, body) != nil {
							return
						}
						event(map[string]any{"kind": "explorer_purchase_reply", "role": selected.ID, "success": success, "request_hex": fmt.Sprintf("%x", plain)})
						continue
					}
					if selected != nil && login567 && explorerState != nil && (frame.ID == 1468 || frame.ID == 1469 || frame.ID == 1470) {
						// 1469/1470 需要先通过 R144 绑定校验(C# BindCharacterRegistration),
						// 绑定失败回 PurchaseReply(false, 3) 而不是继续执行业务。
						if frame.ID == 1469 || frame.ID == 1470 {
							if !explorerBindRegistration(context.Background(), store, selected.ID, frame.ID, frameSequence(frame.Raw), plain) {
								if send(1, frame.ID, gamewire.ExplorerPurchaseReply(false, 3)) != nil {
									return
								}
								event(map[string]any{"kind": "explorer_class_replay_rejected", "command": frame.ID, "request_hex": fmt.Sprintf("%x", plain)})
								continue
							}
						}
						roles, err := store.List(context.Background())
						if err != nil {
							event(map[string]any{"kind": "explorer_class_error", "error": err.Error()})
							continue
						}
						body, handled := explorerState.ClassAction(context.Background(), store, *selected, roles, frame.ID, plain, byte(c.ServerID))
						if !handled {
							event(map[string]any{"kind": "explorer_class_rejected", "command": frame.ID, "request_hex": fmt.Sprintf("%x", plain)})
							continue
						}
						if body != nil && send(1, frame.ID, body) != nil {
							return
						}
						event(map[string]any{"kind": "explorer_class_reply", "command": frame.ID, "role": selected.ID, "request_hex": fmt.Sprintf("%x", plain)})
						continue
					}
					if selected != nil && frame.ID == 1395 {
						if login567 && explorerState != nil {
							if !handleExplorerQuery(plain) {
								return
							}
							continue
						}
						advReq, advErr := gamewire.DecodeAdventureInfoRequest(plain)
						if advErr != nil || advReq.RoleID != selected.ID {
							event(map[string]any{"kind": "adventure_info_rejected", "request_hex": fmt.Sprintf("%x", plain), "error": fmt.Sprint(advErr)})
							continue
						}
						if advReq.Version == "565" {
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
					if selected != nil && frame.Kind == 1 && (frame.ID == 1499 || frame.ID == 2251) {
						// 56.7.15 登录确认(1499)与交互确认(2251):对照 C# Cn115LoginAck1499Handler /
						// Cn115InteractAck2251Handler,固定 8 字节回显应答。
						var reply []byte
						var replyOK bool
						if frame.ID == 1499 {
							reply, replyOK = gamewire.LoginAck1499(plain)
						} else {
							reply, replyOK = gamewire.InteractAck2251(plain)
						}
						if replyOK {
							if send(1, frame.ID, reply) != nil {
								return
							}
							event(map[string]any{"kind": "ack_reply", "command": frame.ID, "role": selected.ID, "plain_bytes": len(reply)})
						}
						continue
					}
					if selected != nil && frame.Kind == 1 && frame.ID == gamewire.BuffSwapEditOpcode {
						// 56.7.15 增益强化保存(C2S 1421):对照 C# Cn115BuffSwapHandler,
						// 先回复 8 字节回执,再推送 1361 绑定快照;任何失败也回失败回执。
						seq := uint16(0)
						if len(frame.Raw) >= 13 {
							seq = binary.LittleEndian.Uint16(frame.Raw[11:13])
						}
						inTown := len(deferredBirth) == 0 && (tutorialSession == nil || !tutorialSession.Active)
						body, success, reason := buffSwap.edit(context.Background(), store, *selected, plain, seq, inTown)
						if !success {
							event(map[string]any{"kind": "buff_swap_rejected", "role": selected.ID, "reason": reason, "request_hex": fmt.Sprintf("%x", plain)})
						}
						if send(1, gamewire.BuffSwapEditOpcode, body) != nil {
							return
						}
						if buffSwap != nil {
							if snap, snapErr := buffSwap.snapshot(context.Background(), store, *selected); snapErr != nil {
								event(map[string]any{"kind": "buff_swap_snapshot_error", "role": selected.ID, "error": snapErr.Error()})
							} else if send(0, gamewire.BuffSwapSnapshotOpcode, snap) != nil {
								return
							}
						}
						event(map[string]any{"kind": "buff_swap_reply", "role": selected.ID, "success": success, "request_hex": fmt.Sprintf("%x", plain)})
						continue
					}
					if selected != nil && frame.ID == 2139 {
						if login567 && explorerState != nil {
							req, err := gamewire.DecodeExplorerBookRegistration(plain)
							if err == nil && (len(deferredBirth) > 0 || tutorialSession != nil && tutorialSession.Active) {
								err = fmt.Errorf("adventure collection registration requires a loaded town actor")
							}
							status, item := "", uint32(0)
							ctx := context.Background()
							if err == nil {
								if req.Book > 1 || explorerState.collection.Books[req.Book] == nil {
									err = fmt.Errorf("unknown explorer book %d", req.Book)
								} else {
									book := explorerState.collection.Books[req.Book]
									groups := explorerState.bookGroups(req.Book)
									// C# Cn110ExplorerWireReplayR144.BookRegistration:按包序列号
									// 绑定稳定操作键,重放同一请求返回 AlreadyRegistered。
									operation, keyErr := explorerReplayKey(ctx, store, selected.ID, explorerReplayBook, frameSequence(frame.Raw), plain)
									if keyErr != nil {
										err = keyErr
									}
									var regErr error
									if err == nil {
										status, item, regErr = store.ExplorerRegisterBook(ctx, selected.ID, starter.Source.Checksum, operation, req.Book, req.Slot, explorerState.collection.ConsumeItem, time.Now().Unix(), groups, book.Resolve, func(groupID uint32) ([]characters.MailAttachment, bool) {
											return explorerState.bookRewards(req.Book, groupID)
										})
									}
									if regErr != nil {
										err = regErr
									}
								}
							}
							success := err == nil && (status == "applied" || status == "already")
							if !success {
								reason := fmt.Sprint(err)
								if err == nil {
									reason = "status=" + status
								}
								event(map[string]any{"kind": "explorer_book_rejected", "reason": reason, "request_hex": fmt.Sprintf("%x", plain)})
								if send(1, 2139, gamewire.ExplorerBookReply(false, req.Operation, req.Book, 0, 3)) != nil {
									return
								}
								continue
							}
							if !explorerNotify("after_book_registration") {
								return
							}
							items, itemsErr := store.Items(ctx, selected.ID)
							if itemsErr != nil {
								event(map[string]any{"kind": "explorer_book_error", "error": itemsErr.Error()})
								continue
							}
							gold, goldErr := store.Gold(ctx, selected.ID)
							if goldErr != nil {
								event(map[string]any{"kind": "explorer_book_error", "error": goldErr.Error()})
								continue
							}
							if send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
								return
							}
							if send(1, 2139, gamewire.ExplorerBookReply(true, req.Operation, req.Book, item, 3)) != nil {
								return
							}
							event(map[string]any{"kind": "explorer_book_saved", "role": selected.ID, "book": req.Book, "slot": req.Slot, "template": item, "status": status})
							if questSession != nil {
								if changed, advErr := questSession.SettleAdventureCollection(); advErr != nil {
									event(map[string]any{"kind": "adventure_registration_quest_progress_error", "error": advErr.Error()})
								} else if changed {
									event(map[string]any{"kind": "adventure_registration_quest_progressed", "role": selected.ID, "template": item})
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
					if selected != nil && frame.ID == 21 && frame.Kind == 1 {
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
						continue
					}
					if cn56 && selected != nil && frame.Kind == 1 && frame.ID == 2040 {
						if !danjinJars.handle(store, *selected, plain, binary.LittleEndian.Uint16(frame.Raw[11:13]), upgradeTickets, len(danjinBonuses) > 0 && medicineTown(), send, event) {
							return
						}
						continue
					}
					if login567 && selected != nil && frame.Kind == 1 && frame.ID == 1787 {
						inTown := townSession != nil && townSession.Role.ID == selected.ID && len(deferredBirth) == 0 && !normalGate && !selectorReturnPending && !landingPending && nextDungeon == nil && (tutorialSession == nil || !tutorialSession.Active)
						if !artifactSession.handle(store, pvfEquipment, *selected, plain, binary.LittleEndian.Uint16(frame.Raw[11:13]), inTown, send, event) {
							return
						}
						continue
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
							if packets, handled, err := handleOdysseyItem(store, *selected, frame.ID, plain, medicineTown(), upgradeTickets); handled {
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
					if selected != nil && frame.Kind == 1 && (frame.ID == 507 || frame.ID == 44) {
						var template uint32
						if frame.ID == 44 && len(plain) == 16 && plain[2] == 0 && plain[15] == 0 {
							template = binary.LittleEndian.Uint32(plain[7:])
						}
						dungeon := tutorialSession != nil && tutorialSession.Active
						if login567 && frame.ID == 507 && len(plain) == 80 && binary.LittleEndian.Uint32(plain[7:]) == 395 {
							packets, err := useOathXP507(store, *selected, oathSeason, upgradeTickets, plain, permanentItems && medicineTown() && raid.roster.Key == 0)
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
						if frame.ID == 44 && template != 0 && len(plain) == 16 {
							if activated, aerr := activatePassCertificate567(store, selected, template, time.Now()); aerr != nil {
								event(map[string]any{"kind": "pass_certificate_rejected", "role": selected.ID, "template": template, "error": aerr.Error()})
								if !rejectItem(44, shopMedicineRefusal44(plain), "通行券激活失败，道具已保留。") {
									return
								}
								continue
							} else if activated {
								slot := binary.LittleEndian.Uint16(plain)
								if _, cerr := store.ConsumeStackable(context.Background(), selected.ID, slot, template); cerr != nil {
									event(map[string]any{"kind": "pass_certificate_consume_error", "role": selected.ID, "template": template, "error": cerr.Error()})
									if !rejectItem(44, shopMedicineRefusal44(plain), "无法消耗通行券，道具已保留。") {
										return
									}
									continue
								}
								if send(1, 44, append([]byte{1}, plain[:11]...)) != nil {
									return
								}
								if latest, ierr := store.Items(context.Background(), selected.ID); ierr == nil {
									if gold, gerr := store.Gold(context.Background(), selected.ID); gerr == nil {
										if send(0, 13, gamewire.MainInventorySnapshot(latest, gold)) != nil {
											return
										}
									}
								}
								sendPassNotifications(compatOpEnv{store: store, role: selected, send: send, event: event}, time.Now())
								event(map[string]any{"kind": "pass_certificate_activated", "role": selected.ID, "template": template})
								continue
							}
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
								packets, used, limit, err = medicines.use507(store, selected.ID, plain, fatiguePotions, dungeon)
							} else {
								rule := medicines.client[template]
								if rule.TownSpeedPercent != 0 {
									if _, ok := gamewire.WithTownSpeed565(actorDetailEntryBody, uint16(selected.ID), rule.TownSpeedPercent); !ok || !medicineTown() {
										err = errTownMedicine
									}
								}
								if err == nil {
									packets, used, limit, err = medicines.use44(store, selected.ID, plain, dungeon, &medicineState, binary.LittleEndian.Uint16(frame.Raw[11:13]), time.Now())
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
								if tutorialSession != nil {
									tutorialSession.FatigueUsed, tutorialSession.FatigueLimit = used, limit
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
							if basicBody, basicErr := gamewire.UserInfoBasic565WithEquipment(uint16(selected.ID), selected.Name, selected.Profession, selected.PackedGrowth(), selected.Level, latest); basicErr != nil {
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
							if basicBody, basicErr := gamewire.UserInfoBasic565WithEquipment(uint16(selected.ID), selected.Name, selected.Profession, selected.PackedGrowth(), selected.Level, latest); basicErr != nil {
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
							targetBody = gamewire.SpaceItemUpdate(3, spaceRowsFor(latest, 3))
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
							if basicBody, basicErr := gamewire.UserInfoBasic565WithEquipment(uint16(selected.ID), selected.Name, selected.Profession, selected.PackedGrowth(), selected.Level, latest); basicErr != nil {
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
						if def.Kind == "[feed]" {
							used, _, feedErr := store.FeedCreature567(context.Background(), selected.ID, slot, template)
							if feedErr != nil {
								event(map[string]any{"kind": "consumable_rejected", "error": feedErr.Error(), "template": template, "slot": slot})
								if !rejectItem(44, shopMedicineRefusal44(plain), feedErr.Error()) {
									return
								}
								continue
							}
							ack := append([]byte{1}, plain[:11]...)
							row := gamewire.EmptyItemRecord(used.Slot)
							if used.Quantity != 0 {
								row = gamewire.StoredItemRecord(used)
							}
							if send(1, 44, ack) != nil ||
								send(0, 14, gamewire.ItemList(0, []gamewire.ItemRecord{row}, false)) != nil {
								return
							}
							items, itemsErr := store.Items(context.Background(), selected.ID)
							if itemsErr != nil {
								event(map[string]any{"kind": "creature_feed_refresh_error", "error": itemsErr.Error()})
								continue
							}
							gold, goldErr := store.Gold(context.Background(), selected.ID)
							if goldErr != nil || send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
								return
							}
							if growth, gerr := activeCreatureGrowth(store, selected.ID); gerr == nil && len(growth) > 0 {
								if send(0, 102, growth) != nil {
									return
								}
							}
							if pets, perr := creatureSnapshot(items); perr == nil && len(pets) > 0 {
								if !sendRaid(pets) {
									return
								}
							}
							event(map[string]any{"kind": "creature_fed", "role": selected.ID, "slot": slot, "template": template, "remaining": used.Quantity})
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
							if boxRow, okBox := boxRules.Boxes[template]; okBox && len(boxRow.Booster) > 0 {
								shopRow = boxRow
							}
						}
						if len(shopRow.Booster) == 0 && (def.Kind == "[unlimited waste]" || def.Kind == "[town status potion]" || def.Kind == "[expert town potion]") {
							// Unlimited/town-status potions are never debited; the
							// client applies their PVF effect on the ack.
							itemsNow, itemErr := store.Items(context.Background(), selected.ID)
							if itemErr != nil {
								continue
							}
							var src characters.Item
							found := false
							for _, it := range itemsNow {
								if it.Space == 0 && it.Slot == slot && it.Template == template && it.Quantity > 0 {
									src, found = it, true
									break
								}
							}
							if !found {
								event(map[string]any{"kind": "consumable_rejected", "error": "unlimited consumable missing", "template": template, "slot": slot})
								continue
							}
							ack := append([]byte{1}, plain[:11]...)
							row := gamewire.StoredItemRecord(src)
							if send(1, 44, ack) != nil || send(0, 14, gamewire.ItemList(0, []gamewire.ItemRecord{row}, false)) != nil {
								return
							}
							goldNow, _ := store.Gold(context.Background(), selected.ID)
							if send(0, 13, gamewire.MainInventorySnapshot(itemsNow, goldNow)) != nil {
								return
							}
							event(map[string]any{"kind": "consumable_used", "role": selected.ID, "slot": slot, "template": template, "kept": true, "item_kind": def.Kind})
							continue
						}
						if len(shopRow.Booster) == 0 && cnIsBoosterKind(def.Kind) {
							box, granted, openErr := cnOpenGenericBox(store, selected.ID, slot, template, def, plain, 1, catalogItem)
							if openErr != nil {
								event(map[string]any{"kind": "booster_rejected", "error": openErr.Error(), "request_hex": fmt.Sprintf("%x", plain), "template": template})
								if !rejectItem(44, shopMedicineRefusal44(plain), itemUseRefusal(openErr, itemNames)) {
									return
								}
								continue
							}
							ack := append([]byte{1}, plain[:11]...)
							boxRow := gamewire.StoredItemRecord(box)
							if box.Quantity == 0 {
								boxRow = gamewire.EmptyItemRecord(box.Slot)
							}
							if send(1, 44, ack) != nil || send(0, 14, gamewire.ItemList(0, []gamewire.ItemRecord{boxRow}, false)) != nil {
								return
							}
							items, itemErr := store.Items(context.Background(), selected.ID)
							if itemErr == nil {
								gold, _ := store.Gold(context.Background(), selected.ID)
								if send(0, 13, gamewire.MainInventorySnapshot(items, gold)) != nil {
									return
								}
							}
							event(map[string]any{"kind": "booster_used", "role": selected.ID, "slot": slot, "template": template, "rewards": len(granted)})
							continue
						}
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
					if selected != nil && frame.ID == 160 && frame.Kind == 1 {
						// CMD160 ENUM_CMDPACKET_USE_BOOSTER_ITEM:开箱道具的专用使用命令
						// (2026-09-16 实测:在背包里双击 [booster] 箱子,客户端显示冷却
						// 但只发这条包;服务端此前完全没有分支,所以箱子既不消耗也没奖励)。
						// 请求实测 8 字节:`u16 格号 + u8 1 + 4 字节 0`。
						var box characters.Item
						var granted []characters.BoosterGranted
						slot, batch, err := gamewire.DecodeWeightedBooster(plain)
						selection := len(plain) > 8
						if selection && len(plain) >= 8 {
							slot = binary.LittleEndian.Uint16(plain)
							batch = 1
							err = nil
						}
						var template uint32
						if err == nil {
							items, listErr := store.Items(context.Background(), selected.ID)
							if listErr != nil {
								err = listErr
							} else {
								for _, row := range items {
									if row.Space == 0 && row.Slot == slot {
										template = row.Template
									}
								}
								if template == 0 {
									err = fmt.Errorf("slot %d holds no stored item", slot)
								}
							}
						}
						row, known := shops.ItemByTemplate(template)
						if *boxPath != "" {
							if r, okBox := boxRules.Boxes[template]; okBox {
								row, known = r, true
							} else {
								known = false
							}
						}
						if err == nil && (questSession == nil || questSession.Role.ID != selected.ID) {
							err = fmt.Errorf("box requires an active role")
						}
						if err == nil {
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
							} else if login567 && odysseyBox(template) {
								box, granted, err = openOdysseyBox(store, questSession.Role, template, plain, upgradeTickets, pvfEquipment, medicineTown())
							} else if passBoosters.hasBox(template) {
								if selection || !medicineTown() {
									err = fmt.Errorf("pass box requires town")
								} else {
									box, granted, err = passBoosters.open(store, questSession.Role, slot, template, batch)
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
									box, granted, err = season567.open(store, questSession.Role, slot, template, batch)
								}
							} else if cn567 && (cloneBoxes567[template] != nil || template == 490720446) {
								if !medicineTown() || selection != (cloneBoxes567[template] != nil) {
									err = fmt.Errorf("invalid town box use")
								} else if selection {
									box, granted, err = openAvatarBox(store, questSession.Role, template, plain, avatarBoxes)
								} else {
									box, granted, err = openStarBox567(store, questSession.Role, slot, batch, upgradeTickets)
								}
							} else if historyBoosters[template] != nil {
								if selection || !medicineTown() {
									err = fmt.Errorf("historical booster requires town")
								} else {
									box, granted, err = historyBoosters.open(store, questSession.Role, slot, template, batch, raid.roster.Key != 0)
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
							} else if !selection && ok && cnIsBoosterKind(def.Kind) && len(row.Booster) == 0 {
								if !medicineTown() {
									err = fmt.Errorf("box requires town")
								} else {
									box, granted, err = cnOpenGenericBox(store, selected.ID, slot, template, def, plain, batch, catalogItem)
								}
							} else if selection && ok && def.Kind == "[booster selection]" && cnHasSelectCategory(def.Source) {
								if !medicineTown() {
									err = fmt.Errorf("selection requires town")
								} else {
									box, granted, err = cnOpenGenericBox(store, selected.ID, slot, template, def, plain, 1, catalogItem)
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
									box, granted, err = openActivityBox(store, questSession.Role, slot, batch, activities.boxes[template], upgradeTickets)
								}
							} else if !selection && permanentItems && storeBooster(template) {
								dungeon := tutorialSession != nil && tutorialSession.Active
								if raid.roster.Key != 0 && storeBoosterExcludesRaid(template) || dungeon && (!storeBoosterAllowsDungeon(template) || !tutorialSession.Loaded || tutorialSession.PlayerDead()) ||
									!dungeon && (townSession == nil || normalGate || selectorReturnPending || landingPending || nextDungeon != nil || len(deferredBirth) != 0) {
									err = fmt.Errorf("selection requires permanent items and town inventory")
								} else {
									box, granted, err = openStoreBooster(store, questSession.Role, slot, template, batch, upgradeTickets)
								}
							} else if !known && !ok && !selection {
								err = fmt.Errorf("item %d is absent from the catalog", template)
							} else if selection {
								box, granted, err = openAvatarBox(store, questSession.Role, template, plain, avatarBoxes)
							} else if int32(questSession.Role.Level) < row.MinimumLevel {
								err = fmt.Errorf("box minimum level not reached")
							} else {
								box, granted, err = openBoosterBatch(store, selected.ID, slot, template, row, catalogItem, batch)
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
						if send(1, 160, gamewire.UsedBooster(slot, template, granted)) != nil {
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
						rewards := make([]map[string]any, 0, len(granted))
						for _, r := range granted {
							rewards = append(rewards, map[string]any{"template": r.Template, "count": r.Count, "slot": r.Slot})
						}
						event(map[string]any{"kind": "booster_used", "role": selected.ID, "slot": slot, "template": template, "rewards": rewards, "remaining": box.Quantity})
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
					if oathReinforce != nil && selected != nil && frame.Kind == 1 && frame.ID == 2417 {
						if townSession != nil && len(deferredBirth) == 0 && (tutorialSession == nil || !tutorialSession.Active) {
							packets, reinforceErr := oathReinforcePackets567(store, oathRules, oathReinforce, *selected, plain)
							if reinforceErr != nil {
								event(map[string]any{"kind": "oath_reinforce_rejected", "role": selected.ID, "request_hex": fmt.Sprintf("%x", plain), "error": reinforceErr.Error()})
							} else {
								event(map[string]any{"kind": "oath_reinforce_saved", "role": selected.ID, "level": int(plain[0]), "group": int(plain[1]), "option": int(plain[2])})
							}
							if !sendRaid(packets) {
								return
							}
							if reinforceErr == nil {
								latest, itemsErr := store.Items(context.Background(), selected.ID)
								if itemsErr == nil && !refreshActorDetail("oath_reinforce", latest, selected.ID, true) {
									return
								}
							}
						}
						continue
					}
					if selected != nil && frame.ID == 19 && (tutorialSession == nil || !tutorialSession.Active) {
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
						case characters.CreatureAddress(move.FromSpace, move.FromSlot) || characters.CreatureAddress(move.ToSpace, move.ToSlot):
							if !cn56 || frame.Kind != 1 || townSession == nil || len(deferredBirth) != 0 {
								err = fmt.Errorf("creature movement requires a ready town actor")
								break
							}
							packets, fame, committed, moveErr := moveCreatureCN(store, *selected, move, actorDetailEntryBody, currentSkillTrees)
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
							selected.Fame, _ = roleFame567(store, selected.ID, latest, selected.Level)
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
							if !ok {
								err = fmt.Errorf("space 1/3 move names no item")
								break
							}
							fromID, toID := normalized.FromID, normalized.ToID
							dragged, known := catalogItem(fromID)
							if !move.ClearAppearance && (!known || !avatarTypeRow(fromID)) {
								err = fmt.Errorf("space 1/3 move source is not an avatar (kind %q, known=%v)", dragged.Kind, known)
								break
							}
							if toID != 0 && !avatarTypeRow(toID) {
								held, known := catalogItem(toID)
								err = fmt.Errorf("space 1/3 move destination is not an avatar (kind %q, known=%v)", held.Kind, known)
								break
							}
							view, wearErr := moveAvatarWithPreview(store, *selected, normalized, actorDetailEntryBody, currentSkillTrees, pvfEquipment)
							if wearErr != nil {
								err = wearErr
								break
							}
							if login567 {
								artifactSession.syncOutfit(pvfEquipment, *selected, view.items)
							}
							selected.Fame, _ = roleFame567(store, selected.ID, view.items, selected.Level)
							if townSession != nil && townSession.Role.ID == selected.ID {
								townSession.Role.Fame = selected.Fame
							}
							if questSession != nil && questSession.Role.ID == selected.ID {
								questSession.Role.Fame = selected.Fame
							}
							if send(1, 19, gamewire.AvatarMoveAck(move)) != nil {
								return
							}
							for _, p := range view.frames {
								if send(p.Kind, p.ID, p.Body) != nil {
									return
								}
								event(map[string]any{"kind": p.Name, "role": selected.ID, "reason": "avatar_move_committed", "plain_bytes": len(p.Body)})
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
							var view equipmentMoveView
							shuffled, shuffleErr := store.SwapEquipmentSlots(context.Background(), selected.ID, 1, srcSlot, 1, dstSlot, srcID, dstID,
								view.prepare(srcSlot, dstSlot, *selected, nil, currentSkillTrees, 0))
							if shuffleErr != nil {
								err = shuffleErr
								break
							}
							// 应答与"每件一条包"的约定同 1↔3 分支:行尾 u32 由物品表类型决定
							// (`avatarTypeRow`),清空的格子写删格行并且**不带**那 4 字节。
							sourceRow := gamewire.SpaceRow{Record: view.source, TableTypeAtMostEleven: shuffled.DestinationHad}
							destinationRow := gamewire.SpaceRow{Record: view.destination, TableTypeAtMostEleven: true}
							if send(1, 19, gamewire.ItemMoveAck(move.FromSpace, move.FromSlot, move.ToSpace, move.ToSlot)) != nil {
								return
							}
							if send(0, 14, gamewire.SpaceItemUpdate(1, []gamewire.SpaceRow{sourceRow})) != nil {
								return
							}
							if send(0, 14, gamewire.SpaceItemUpdate(1, []gamewire.SpaceRow{destinationRow})) != nil {
								return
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
					if selected != nil && frame.ID == 18 && frame.Kind == 1 {
						// 丢弃物品(ENUM_CMDPACKET_DELETE_ITEM)。用户 v78 实测反馈
						// "无法正常丢弃 然后也无法挪动了":客户端发出 CMD18 后一直等应答,
						// 服务端此前没有任何分支,确认框不关、后续拖动也一起被挡住。
						// 请求排布与 NOTI18 排布见 internal/characters/discard.go 与
						// internal/gamewire/discard.go 的取证注释。
						request, err := characters.DecodeItemRemoval(plain)
						if err == nil && (request.Reason == 2 || request.Reason == 3 || request.Reason == 5) {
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
						// 争霸赛返回账号累计兑换数，其余尚无购买记录的商店保留空列表。
						query, qerr := characters.DecodeShopPurchaseCountQuery(plain)
						if qerr != nil {
							event(map[string]any{"kind": "shop_purchase_count_rejected", "error": qerr.Error(), "request_hex": fmt.Sprintf("%x", plain)})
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
					// 国服 56.7.15 客户端点击“天域华光启封”实际发送 2475 空包（13字节帧、无请求体）；
					// 2474 为同语义的兼容入口。两者与 2260 共用装备库变换事务。
					holyUnseal2475 := frame.ID == 2475 && len(plain) == 0
					if cn56 && selected != nil && frame.Kind == 1 && len(frame.Raw) >= 13 && (frame.ID == 2260 || frame.ID == 2474 || holyUnseal2475) {
						key := fmt.Sprintf("armory:%s:%d:%d", base, frame.ID, binary.LittleEndian.Uint16(frame.Raw[11:13]))
						ready := townSession != nil && len(deferredBirth) == 0 && (tutorialSession == nil || !tutorialSession.Active)
						response, changeErr := armory.changeEquipment(store, *selected, frame.ID, key, plain, ready)
						holy := frame.ID == 2474 || holyUnseal2475
						if holy {
							// 原生顺序：成功时先发 2610 装备库快照，再回启封回执，最后刷新角色。
							if changeErr != nil {
								event(map[string]any{"kind": "armory_transform_rejected", "role": selected.ID, "command": frame.ID, "error": changeErr.Error()})
								if notice, err := gamewire.SystemNotice(uint16(selected.ID), armoryNotice(changeErr)); err == nil && send(0, 12, notice) != nil {
									return
								}
								if send(1, frame.ID, response) != nil {
									return
								}
								continue
							}
							latest, err := store.Items(context.Background(), selected.ID)
							if err != nil {
								event(map[string]any{"kind": "armory_transform_refresh_error", "role": selected.ID, "error": err.Error()})
								return
							}
							if !sendArmory(selected.ID, latest) || send(1, frame.ID, response) != nil {
								return
							}
							event(map[string]any{"kind": "armory_holy_unsealed", "role": selected.ID, "command": frame.ID})
							if !refreshActorDetail("armory_transform", latest, selected.ID, true) ||
								!refreshWorn("armory_transform_saved", map[string]any{"command": frame.ID}) {
								return
							}
							continue
						}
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
						if townSession == nil || len(deferredBirth) > 0 || tutorialSession != nil && tutorialSession.Active {
							exchangeErr = fmt.Errorf("disjoint requires a loaded town actor")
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
						req, _ := gamewire.DecodeDisjointRequest(plain)
						if !replay {
							activity.passGain567("disjoint:"+key, map[string]uint32{"Equipment_Disjoint": uint32(len(req.SourceSlots))})
						}
						event(map[string]any{"kind": "equipment_disjoint_committed", "role": selected.ID, "source_slots": req.SourceSlots, "npc": req.Context, "reward_stacks": len(rows), "replay": replay})
						packets, refreshErr := machine.refresh(ctx, store, selected.ID, req, rows)
						if refreshErr != nil {
							event(map[string]any{"kind": "equipment_disjoint_refresh_error", "error": refreshErr.Error()})
							return
						}
						if !sendRaid(packets) {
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
					if selected != nil && tutorialSession != nil && tutorialSession.Loaded && dungeonWornRefreshPending && frame.ID != 37 &&
						!dungeonReadyAt.IsZero() && time.Since(dungeonReadyAt) >= 350*time.Millisecond {
						// 客户端在 NOTI30 之后发出的请求,且已经过了场景收尾(>=350ms);
						// 此时补发穿戴列表,重登记比较表参照物。N30 后 10ms 内自动发来的
						// C585 不算就绪信号,否则外观包会在加载画面前被丢掉。
						dungeonWornRefreshPending = false
						dungeonRefreshDue = nil
						dungeonReadyAt = time.Time{}
						if !refreshWorn("worn_refreshed_after_dungeon_room_ready", map[string]any{"trigger": frame.ID, "map": tutorialSession.Room.ID}) {
							return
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
						for _, p := range tr.packets {
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
							event(map[string]any{"kind": p.Name, "role": selected.ID, "command": p.ID, "dungeon": tutorialSession.Dungeon.ID, "plain_bytes": len(p.Body)})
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
					if selected != nil && tutorialSession != nil && (frame.ID == 15 || frame.ID == 16 || frame.ID == 19 || frame.ID == 37 || frame.ID == 39 || frame.ID == 43 || frame.ID == 44 || frame.ID == 143 || frame.ID == 45 || frame.ID == 117 || frame.ID == 191 || frame.ID == 46 || frame.ID == 47 || frame.ID == 393 || frame.ID >= 69 && frame.ID <= 72) {
						if frame.ID == 46 && !tutorialSession.Odyssey && tutorialSession.ResultPackets == nil && questSession != nil {
							tutorialSession.QuestExperiencePreview = questSession.CompletionExperience
						}
						wasCleared := tutorialSession.RaidRoomCleared
						resultBefore := tutorialSession.ResultPackets != nil
						previousAwakening := selected.Awakening
						oldCompleted, oldFatigue := tutorialSession.Completed, tutorialSession.FatigueUsed
						conquestDeath := frame.ID == 39 && conquest.scene == tutorialSession && !tutorialSession.Dead[conquestActor(plain)]
						packets, err := tutorialSession.Handle(frame.ID, plain)
						if err != nil {
							event(map[string]any{"kind": "tutorial_request_rejected", "command": frame.ID, "error": err.Error()})
							if frame.ID == 16 {
								if send(1, 16, []byte{0, 4, 0}) != nil {
									return
								}
								if (tutorialSession.Dungeon.EntryFatigue != 0 || tutorialSession.Dungeon.SeonNormal()) && !tutorialSession.Active {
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
						activity.ordinary(*selected, tutorialSession, oldCompleted, oldFatigue)
						if frame.ID == 16 && tutorialSession.Dungeon.SeonNormal() {
							d := tutorialSession.Dungeon
							event(map[string]any{"kind": "seon_dungeon_started", "role": selected.ID, "dungeon": d.ID, "difficulty": d.Difficulty, "maze": d.MazeIndex, "map": tutorialSession.Room.ID})
						}
						if frame.ID == 43 {
							activity.acquired(tutorialSession, plain, catalogItem)
						}
						if frame.ID == 16 && tutorialSession.Dungeon.EntryFatigue != 0 {
							selected.FatigueUsed, selected.Fatigue = tutorialSession.FatigueUsed, tutorialSession.FatigueLimit
							event(map[string]any{"kind": "order_dungeon_entered", "role": selected.ID, "dungeon": tutorialSession.Dungeon.ID, "maze": tutorialSession.Dungeon.MazeIndex, "fatigue_used": selected.FatigueUsed})
						}
						for _, p := range packets {
							if send(p.Kind, p.ID, p.Body) != nil {
								return
							}
							os.WriteFile(filepath.Join(*out, fmt.Sprintf("%s-%s.bin", base, p.Name)), p.Body, 0600)
							event(map[string]any{"kind": p.Name, "command": p.ID, "plain_bytes": len(p.Body), "dungeon": tutorialSession.Dungeon.ID, "map": tutorialSession.Room.ID})
						}
						if login567 && frame.ID == 46 && !resultBefore && tutorialSession.ResultPackets != nil && !tutorialSession.Raid && tutorialSession.Completed && tutorialSession.Dungeon.ID != 0 {
							outcome, seasonErr := seasonDungeonClear567(context.Background(), store, oathSeason, *selected, tutorialSession.Dungeon.ID, tutorialSession.Dungeon.Difficulty, tutorialSession.Run, time.Now())
							if seasonErr != nil {
								event(map[string]any{"kind": "season_dungeon_clear_error", "role": selected.ID, "dungeon": tutorialSession.Dungeon.ID, "error": seasonErr.Error()})
							} else if outcome.Applied {
								seasonPackets, notifyErr := storedOathEntry567(store, oathSeason, selected.Level)
								if notifyErr != nil {
									event(map[string]any{"kind": "season_notify_error", "role": selected.ID, "error": notifyErr.Error()})
								} else {
									for _, pkt := range seasonPackets {
										if send(pkt.Kind, pkt.ID, pkt.Body) != nil {
											return
										}
									}
								}
								event(map[string]any{"kind": "season_dungeon_cleared", "role": selected.ID, "dungeon": outcome.SourceID, "difficulty": tutorialSession.Dungeon.Difficulty, "source_type": outcome.SourceType, "base": outcome.Base, "ratio": outcome.Ratio, "gain": outcome.Gain, "experience": outcome.Experience})
							}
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
							if (frame.ID == 37 || conquestDeath) && !conquestRequest(frame.ID, plain) {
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
