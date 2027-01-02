package release

import "testing"

func TestParseReleaseNames(t *testing.T) {
	cases := []struct {
		name string
		want Info
	}{
		{
			name: "Dune.Part.Two.2024.2160p.UHD.BluRay.Remux.DV.HDR.HEVC.DTS-HD.MA.7.1-Example",
			want: Info{Quality: "4K_DV", Codec: "HEVC", Resolution: "2160p", Source: "BD", Audio: "DTS", Group: "Example"},
		},
		{
			name: "Фильм (2023) 2160p HDR10 WEB-DL x265 Дубляж [Rus Sub]",
			want: Info{Quality: "4K_HDR", Codec: "HEVC", VoiceStudio: "Дубляж", HasRUSubs: true, Resolution: "2160p", Source: "WEB-DL"},
		},
		{
			name: "Movie.2022.2160p.WEB-DL.AV1",
			want: Info{Quality: "4K", Codec: "AV1", Resolution: "2160p", Source: "WEB-DL"},
		},
		{
			name: "LostFilm.S01E02.1080p.WEB-DL.x264",
			want: Info{Quality: "1080p", Codec: "AVC", VoiceStudio: "LostFilm", Season: 1, Episode: 2, Resolution: "1080p", Source: "WEB-DL"},
		},
		{
			name: "Сериал.Сезон 2.Серия 5.720p.Кубик в Кубе.Rus Eng Sub",
			want: Info{Quality: "720p", VoiceStudio: "Кубик в Кубе", HasRUSubs: true, Season: 2, Episode: 5, Resolution: "720p"},
		},
		{
			name: "Old.Movie.2001.DVDRip.XviD",
			want: Info{Quality: "SD", Source: "DVD"},
		},
		{
			name: "Some.Release.Name",
			want: Info{Quality: "Auto"},
		},
		{
			name: "Film.2020.1080p.WEB-DL.H.264.AniLibria",
			want: Info{Quality: "1080p", Codec: "AVC", VoiceStudio: "AniLibria", Resolution: "1080p", Source: "WEB-DL"},
		},
		{
			name: "Film.2020.1080p.WEB-DL.H.265.Sony Sci-Fi",
			want: Info{Quality: "1080p", Codec: "HEVC", VoiceStudio: "Sony Sci-Fi", Resolution: "1080p", Source: "WEB-DL"},
		},
	}
	for _, tc := range cases {
		got := Parse(tc.name)
		if got != tc.want {
			t.Errorf("Parse(%q)\n got  %+v\n want %+v", tc.name, got, tc.want)
		}
	}
}

func TestDVDRipIsNotDolbyVision(t *testing.T) {
	info := Parse("Movie.2001.DVDRip.1080p.AVC")
	if info.Quality != "1080p" {
		t.Fatalf("DVDRip must not count as Dolby Vision, got quality %q", info.Quality)
	}
	info = Parse("Movie.2001.2160p.DVDRip")
	if info.Quality != "4K" {
		t.Fatalf("2160p DVDRip without real DV/HDR must be 4K, got %q", info.Quality)
	}
}

func TestNormalizeStudio(t *testing.T) {
	if NormalizeStudio("  LostFilm ") != "lostfilm" || NormalizeStudio("Кубик  в Кубе") != "кубик в кубе" {
		t.Fatal("NormalizeStudio mismatch")
	}
}

// AnitomyCases is a table of real file names from erengy/anitomy test/data.json
// (MPL-2.0) mapped to the fields supported by this package.
type anitomyCase struct {
	name         string
	group        string // matched against Fansub or Group
	crc          string
	source       string
	audio        string
	container    string
	containerSet bool
	resolution   string
	episode      int
	hasEpisode   bool
	rangeStart   int
	rangeEnd     int
	hasRange     bool
	version      int
	hasVersion   bool
	uncensored   bool
	complete     bool
	end          bool
}

func TestParseAnitomyCases(t *testing.T) {
	cases := []anitomyCase{
		{name: "[TaigaSubs]_Toradora!_(2008)_-_01v2_-_Tiger_and_Dragon_[1280x720_H.264_FLAC][1234ABCD].mkv", group: "TaigaSubs", crc: "1234ABCD", audio: "FLAC", container: "mkv", containerSet: true, resolution: "1280x720", episode: 1, hasEpisode: true, version: 2, hasVersion: true},
		{name: "[ANBU]_Princess_Lover!_-_01_[2048A39A].mkv", group: "ANBU", crc: "2048A39A", container: "mkv", containerSet: true, episode: 1, hasEpisode: true},
		{name: "[ANBU-Menclave]_Canaan_-_01_[1024x576_H.264_AAC][12F00E89].mkv", group: "ANBU-Menclave", crc: "12F00E89", audio: "AAC", container: "mkv", containerSet: true, resolution: "1024x576", episode: 1, hasEpisode: true},
		{name: "[ANBU-umai]_Haiyoru!_Nyaru-Ani_[596DD8E6].mkv", group: "ANBU-umai", crc: "596DD8E6", container: "mkv", containerSet: true},
		{name: "[BakaWolf-m.3.3.w] Special A 01 (H.264) [C83164B9].mkv", group: "BakaWolf-m.3.3.w", crc: "C83164B9", container: "mkv", containerSet: true, episode: 1, hasEpisode: true},
		{name: "[chibi-Doki] Seikon no Qwaser - 13v0 (Uncensored Director's Cut) [988DB090].mkv", group: "chibi-Doki", crc: "988DB090", container: "mkv", containerSet: true, episode: 13, hasEpisode: true, version: 0, hasVersion: true, uncensored: true},
		{name: "[Chihiro]_Kono_Aozora_ni_Yakusoku_Wo_10_v2_[DVD][h264][C83D206B].mkv", group: "Chihiro", crc: "C83D206B", source: "DVD", container: "mkv", containerSet: true, episode: 10, hasEpisode: true, version: 2, hasVersion: true},
		{name: "[Coalgirls]_Toradora_ED2_(704x480_DVD_AAC)_[3B65D1E6].mkv", group: "Coalgirls", crc: "3B65D1E6", source: "DVD", audio: "AAC", container: "mkv", containerSet: true, resolution: "704x480", episode: 2, hasEpisode: true},
		{name: "[Conclave-Mendoi]_Mobile_Suit_Gundam_00_S2_-_01v2_[1280x720_H.264_AAC][4863FBE8].mkv", group: "Conclave-Mendoi", crc: "4863FBE8", audio: "AAC", container: "mkv", containerSet: true, resolution: "1280x720", episode: 1, hasEpisode: true, version: 2, hasVersion: true},
		{name: "[DB]_Bleach_225_[C63D149C].avi", group: "DB", crc: "C63D149C", container: "avi", containerSet: true, episode: 225, hasEpisode: true},
		{name: "[Frostii]_Nodame_Cantabile_Finale_-_00_[73AD0735].mkv", group: "Frostii", crc: "73AD0735", container: "mkv", containerSet: true},
		{name: "[Hard-Boiled FS]FullMetalAlchemist_09.rmvb", group: "Hard-Boiled FS", container: "rmvb", containerSet: true, episode: 9, hasEpisode: true},
		{name: "[HorribleSubs] Tower of Druaga - Sword of Uruk - 04 [480p].mkv", group: "HorribleSubs", container: "mkv", containerSet: true, resolution: "480p", episode: 4, hasEpisode: true},
		{name: "[Juuni.Kokki]-(Les.12.Royaumes)-[Ep.24]-[x264+OGG]-[JAP+FR+Sub.FR]-[Chap]-[AzF].mkv", audio: "OGG", container: "mkv", containerSet: true, episode: 24, hasEpisode: true},
		{name: "[KAF-TEAM]_One_Piece_Movie_9_vostfr_HD.avi", group: "KAF-TEAM", container: "avi", containerSet: true},
		{name: "[kito].Nazca.episode.01.DVDRip.[x264.He-aac.{Jpn}+Sub{Fr}].mkv", group: "kito", source: "DVD", container: "mkv", containerSet: true, episode: 1, hasEpisode: true},
		{name: "[Lambda-Delta]_Umineko_no_Naku_Koro_ni_-_11_[848x480_H.264_AAC][943106AD].mkv", group: "Lambda-Delta", crc: "943106AD", audio: "AAC", container: "mkv", containerSet: true, resolution: "848x480", episode: 11, hasEpisode: true},
		{name: "[SS]_Kemono_no_Souja_Erin_-_12_(1280x720_h264)_[0F5F884F].mkv", group: "SS", crc: "0F5F884F", container: "mkv", containerSet: true, resolution: "1280x720", episode: 12, hasEpisode: true},
		{name: "[Taka]_Fullmetal_Alchemist_(2009)_04_[720p][40F2A957].mp4", group: "Taka", crc: "40F2A957", container: "mp4", containerSet: true, resolution: "720p", episode: 4, hasEpisode: true},
		{name: "[UTW-TMD]_Summer_Wars_[BD][h264-720p][TrueHD5.1][9F311DAB].mkv", group: "UTW-TMD", crc: "9F311DAB", source: "BD", audio: "TrueHD", container: "mkv", containerSet: true, resolution: "720p"},
		{name: "[ValdikSS]_First_Squad_The_Morment_Of_Truth_[720x576_h264_dvdscr_eng_hardsub].mkv", group: "ValdikSS", container: "mkv", containerSet: true, resolution: "720x576"},
		{name: "Code_Geass_R2_TV_[20_of_25]_[ru_jp]_[HDTV]_[Varies_&_Cuba77_&_AnimeReactor_RU].mkv", source: "HDTV", container: "mkv", containerSet: true, episode: 20, hasEpisode: true},
		{name: "Evangelion_1.11_You_Are_(Not)_Alone_(2009)_[1080p,BluRay,x264,DTS-ES]_-_THORA.mkv", group: "THORA", source: "BD", audio: "DTS", container: "mkv", containerSet: true, resolution: "1080p"},
		{name: "Evangelion_1.11_You_Are_(Not)_Alone_[1080p,BluRay,x264,DTS-ES]_-_THORA.mkv", group: "THORA", source: "BD", audio: "DTS", container: "mkv", containerSet: true, resolution: "1080p"},
		{name: "Eve no Jikan 2 [88F4F7F0].mkv", crc: "88F4F7F0", container: "mkv", containerSet: true, episode: 2, hasEpisode: true},
		{name: "Gin'iro_no_Kami_no_Agito_(2006)_[1080p,BluRay,x264,DTS]_-_THORA.mkv", group: "THORA", source: "BD", audio: "DTS", container: "mkv", containerSet: true, resolution: "1080p"},
		{name: "Magical Girl Lyrical Nanoha A's - 01.DVD[H264.AAC][DGz][7A8A7769].mkv", group: "DGz", crc: "7A8A7769", source: "DVD", audio: "AAC", container: "mkv", containerSet: true, episode: 1, hasEpisode: true},
		{name: "Mobile_Suit_Gundam_00_Season_2_Ep07_A_Reunion_and_a_Parting_[1080p,BluRay,x264]_-_THORA.mkv", group: "THORA", source: "BD", container: "mkv", containerSet: true, resolution: "1080p", episode: 7, hasEpisode: true},
		{name: "Noein_[01_of_24]_[ru_jp]_[bodlerov_&_torrents_ru].mkv", container: "mkv", containerSet: true, episode: 1, hasEpisode: true},
		{name: "ponyo_on_the_cliff_by_the_sea[h264.dts][niizk].mkv", group: "niizk", audio: "DTS", container: "mkv", containerSet: true},
		{name: "[Seto_Otaku]_AIKa_ZERO_OVA_-_01_[BD][1920x1080_H264-Flac][6730D40A].mkv", group: "Seto_Otaku", crc: "6730D40A", source: "BD", audio: "FLAC", container: "mkv", containerSet: true, resolution: "1920x1080", episode: 1, hasEpisode: true},
		{name: "[a4e]R.O.D_the_TV_01[divx5.2.1].mkv", group: "a4e", container: "mkv", containerSet: true, episode: 1, hasEpisode: true},
		{name: "Ghost_in_the_Shell_Stand_Alone_Complex_2nd_GIG_Ep05v2_EXCAVATION_[720p,HDTV,x264,AAC_5.1]_-_THORA.mkv", group: "THORA", source: "HDTV", audio: "AAC", container: "mkv", containerSet: true, resolution: "720p", episode: 5, hasEpisode: true, version: 2, hasVersion: true},
		{name: "Ghost_in_the_Shell_Stand_Alone_Complex_2nd_GIG_Ep06_Pu239_[720p,HDTV,x264,AAC_5.1]_-_THORA.mkv", group: "THORA", source: "HDTV", audio: "AAC", container: "mkv", containerSet: true, resolution: "720p", episode: 6, hasEpisode: true},
		{name: "Fate_Stay_Night_Ep05_The_Two_Magi_Part1_[720p,BluRay,x264]_-_THORA.mkv", group: "THORA", source: "BD", container: "mkv", containerSet: true, resolution: "720p", episode: 5, hasEpisode: true},
		{name: "[RaX]Mezzo(DSA)_-_05_-_[x264_ogg]_[585d9971].mkv", group: "RaX", crc: "585D9971", audio: "OGG", container: "mkv", containerSet: true, episode: 5, hasEpisode: true},
		{name: "[AKH-SWE]_Fullmetal_Alchemist_(2009)_02v2_[H.264.AAC][7B2C5E8B].mkv", group: "AKH-SWE", crc: "7B2C5E8B", audio: "AAC", container: "mkv", containerSet: true, episode: 2, hasEpisode: true, version: 2, hasVersion: true},
		{name: "[FuktLogik][Sayonara_Zetsubou_Sensei][01][DVDRip][x264_AC3].mkv", group: "FuktLogik", source: "DVD", audio: "AC3", container: "mkv", containerSet: true, episode: 1, hasEpisode: true},
		{name: "[Ayu]_Kiddy_Grade_2_-_Pilot_[H264_AC3][650B731B].mkv", group: "Ayu", crc: "650B731B", audio: "AC3", container: "mkv", containerSet: true},
		{name: "[Darksoul-Subs] Tatakau Shisho - The Book of Bantorra [848x480 XVID_MP3].mkv", group: "Darksoul-Subs", audio: "MP3", container: "mkv", containerSet: true, resolution: "848x480"},
		{name: "[ACX]Neon_Genesis_Evangelion_-_Platinum_-_06_-_Showdown_in_Tokyo_3_[SaintDeath]_[CBDB8577].mkv", group: "ACX", crc: "CBDB8577", container: "mkv", containerSet: true, episode: 6, hasEpisode: true},
		{name: "[Himatsubushi]_Sora_no_Woto_-_01_-_H264_-_720p_-_E83AD672.mkv", group: "Himatsubushi", crc: "E83AD672", container: "mkv", containerSet: true, resolution: "720p", episode: 1, hasEpisode: true},
		{name: "[EroGaKi-Team]_Nurse_Witch_Komugi-chan_Magikarte_02.5_[902BB314].mkv", group: "EroGaKi-Team", crc: "902BB314", container: "mkv", containerSet: true},
		{name: "Ookiku Furikabutte S2 - 09 (Central Anime) [BD841253].mkv", group: "Central Anime", crc: "BD841253", container: "mkv", containerSet: true, episode: 9, hasEpisode: true},
		{name: "[HorribleSubs] HEROMAN - 10_(XviD_AnimeSenshi).mkv", group: "HorribleSubs", container: "mkv", containerSet: true, episode: 10, hasEpisode: true},
		{name: "Detective Conan - 316-317 [DCTP][2411959B].mkv", group: "DCTP", crc: "2411959B", container: "mkv", containerSet: true, episode: 316, hasEpisode: true, rangeStart: 316, rangeEnd: 317, hasRange: true},
		{name: "[N LogN Fansubs] Angel Beats (9).mkv", group: "N LogN Fansubs", container: "mkv", containerSet: true, episode: 9, hasEpisode: true},
		{name: "To_Aru_Kagaku_no_Railgun_13-15_[BD_1080p][AtsA]", group: "AtsA", source: "BD", resolution: "1080p", episode: 13, hasEpisode: true, rangeStart: 13, rangeEnd: 15, hasRange: true},
		{name: "Juuousei_-_01_[Black_Sheep][HDTV_H264_AAC][803DA487].mkv", group: "Black_Sheep", crc: "803DA487", source: "HDTV", audio: "AAC", container: "mkv", containerSet: true, episode: 1, hasEpisode: true},
		{name: "[RNA]_Sakura_Taisen_New_York_NY_Ep_2_[1590D378].avi", group: "RNA", crc: "1590D378", container: "avi", containerSet: true, episode: 2, hasEpisode: true},
		{name: "Hayate no Gotoku 2nd Season 24 (Blu-Ray 1080p) [Chihiro]", group: "Chihiro", source: "BD", resolution: "1080p", episode: 24, hasEpisode: true},
		{name: "[BluDragon] Blue Submarine No.6 (DVD, R2, Dual Audio) V3", group: "BluDragon", source: "DVD", version: 3, hasVersion: true},
		{name: "Chrono Crusade ep. 1-5", episode: 1, hasEpisode: true, rangeStart: 1, rangeEnd: 5, hasRange: true},
		{name: "[gg]_Kimi_ni_Todoke_2nd_Season_-_00_[BF735BC4].mkv", group: "gg", crc: "BF735BC4", container: "mkv", containerSet: true},
		{name: "K-ON!_Ep03_Training!_[1080p,BluRay,x264]_-_THORA.mkv", group: "THORA", source: "BD", container: "mkv", containerSet: true, resolution: "1080p", episode: 3, hasEpisode: true},
		{name: "K-ON!!_Ep08_Career_Plan!_[1080p,BluRay,x264]_-_THORA.mkv", group: "THORA", source: "BD", container: "mkv", containerSet: true, resolution: "1080p", episode: 8, hasEpisode: true},
		{name: "[SFW]_Queen's_Blade_S2", group: "SFW"},
		{name: "Evangelion_1.0_You_Are_[Not]_Alone_(1080p)_[@Home]", group: "@Home", resolution: "1080p"},
		{name: "[Ayako]_Infinite_Stratos_-_IS_-_01v2_[XVID][400p][29675B71].avi", group: "Ayako", crc: "29675B71", container: "avi", containerSet: true, resolution: "400p", episode: 1, hasEpisode: true, version: 2, hasVersion: true},
		{name: "[E-HARO Raws] Kore wa Zombie desu ka - 03 (TV 1280x720 h264 AAC) [888E4991].mkv", group: "E-HARO Raws", crc: "888E4991", audio: "AAC", container: "mkv", containerSet: true, resolution: "1280x720", episode: 3, hasEpisode: true},
		{name: "[Edomae Subs] Kore wa Zombie desu ka  Episode 2.mkv", group: "Edomae Subs", container: "mkv", containerSet: true, episode: 2, hasEpisode: true},
		{name: "Juuni.Kokki.Ep.5.avi", container: "avi", containerSet: true, episode: 5, hasEpisode: true},
		{name: "Juuni Kokki Ep.5.avi", container: "avi", containerSet: true, episode: 5, hasEpisode: true},
		{name: "[Keroro].148.[Xvid.mp3].[FE68D5F1].avi", crc: "FE68D5F1", audio: "MP3", container: "avi", containerSet: true, episode: 148, hasEpisode: true},
		{name: "5_centimeters_per_second[1904x1072.h264.flac][niizk].mkv", group: "niizk", audio: "FLAC", container: "mkv", containerSet: true, resolution: "1904x1072"},
		{name: "[Yoroshiku]_009-1_-_02_(H264)_[36D2444D].mkv", group: "Yoroshiku", crc: "36D2444D", container: "mkv", containerSet: true, episode: 2, hasEpisode: true},
		{name: "After War Gundam X - 1x03 - My Mount is Fierce!.mkv", container: "mkv", containerSet: true, episode: 3, hasEpisode: true},
		{name: "[HorribleSubs] The World God Only Knows 2 - 03 [720p].mkv", group: "HorribleSubs", container: "mkv", containerSet: true, resolution: "720p", episode: 3, hasEpisode: true},
		{name: "Macross Frontier - Sayonara no Tsubasa (Central Anime, 720p) [46B35E25].mkv", group: "Central Anime", crc: "46B35E25", container: "mkv", containerSet: true, resolution: "720p"},
		{name: "[Nubles] Space Battleship Yamato 2199 (2012) episode 18 (720p 8 bit AAC)[BA70BA9C]", group: "Nubles", crc: "BA70BA9C", audio: "AAC", resolution: "720p", episode: 18, hasEpisode: true},
		{name: "[Nubles] Space Battleship Yamato 2199 (2012) episode 18 (720p 10 bit AAC)[1F56D642]", group: "Nubles", crc: "1F56D642", audio: "AAC", resolution: "720p", episode: 18, hasEpisode: true},
		{name: "[FFF] Red Data Girl - 10v0 [29EA865B].mkv", group: "FFF", crc: "29EA865B", container: "mkv", containerSet: true, episode: 10, hasEpisode: true, version: 0, hasVersion: true},
		{name: "[CMS] Magical☆Star Kanon 100% OVA[DVD][E9F43685].mkv", group: "CMS", crc: "E9F43685", source: "DVD", container: "mkv", containerSet: true},
		{name: "[Doremi].Ro-Kyu-Bu!.SS.01.[C1B5CE5D].mkv", group: "Doremi", crc: "C1B5CE5D", container: "mkv", containerSet: true, episode: 1, hasEpisode: true},
		{name: "[Raizel] Persona 4 The Animation Episode 13 - A Stormy Summer Vacation Part 1  [BD_1080p_Dual_Audio_FLAC_Hi10p][8A45634B].mkv", group: "Raizel", crc: "8A45634B", source: "BD", audio: "FLAC", container: "mkv", containerSet: true, resolution: "1080p", episode: 13, hasEpisode: true},
		{name: "[Hien] Kotoura-san - Special Short Anime 'Haruka's Room' - 01 [BD 1080p H.264 10-bit AAC][6B6BE015].mkv", group: "Hien", crc: "6B6BE015", source: "BD", audio: "AAC", container: "mkv", containerSet: true, resolution: "1080p", episode: 1, hasEpisode: true},
		{name: "[R-R] Diebuster.EP1 (720p.Hi10p.AC3) [82E36A36].mkv", group: "R-R", crc: "82E36A36", audio: "AC3", container: "mkv", containerSet: true, resolution: "720p", episode: 1, hasEpisode: true},
		{name: "Aim_For_The_Top!_Gunbuster-ep1.BD(H264.FLAC.10bit)[KAA][69ECCDCF].mkv", group: "KAA", crc: "69ECCDCF", source: "BD", audio: "FLAC", container: "mkv", containerSet: true, episode: 1, hasEpisode: true},
		{name: "[Rakuda].Gift.~eternal.rainbow~.01.dvd.h.264.vorbis.mkv", group: "Rakuda", source: "DVD", audio: "Vorbis", container: "mkv", containerSet: true, episode: 1, hasEpisode: true},
		{name: "[Jumonji-Giri]_[Shinsen-Subs][ASF]_D.C.II_Da_Capo_II_Ep01_(a1fc58a7).mkv", group: "Jumonji-Giri", crc: "A1FC58A7", container: "mkv", containerSet: true, episode: 1, hasEpisode: true},
		{name: "[Mobile Suit Gundam Seed Destiny HD REMASTER][07][Big5][720p][AVC_AAC][encoded by SEED].mp4", audio: "AAC", container: "mp4", containerSet: true, resolution: "720p", episode: 7, hasEpisode: true},
		{name: "「K」 Image Blu-ray WHITE & BLACK - Main (BD 1280x720 AVC AAC).mp4", source: "BD", audio: "AAC", container: "mp4", containerSet: true, resolution: "1280x720"},
		{name: "[[Zero-Raws] Shingeki no Kyojin - 05 (MBS 1280x720 x264 AAC).mp4", group: "Zero-Raws", audio: "AAC", container: "mp4", containerSet: true, resolution: "1280x720", episode: 5, hasEpisode: true},
		{name: "[52wy][SlamDunk][001][Jpn_Chs_Cht][x264_aac][DVDRip][7FE2C873].mkv", group: "52wy", crc: "7FE2C873", source: "DVD", audio: "AAC", container: "mkv", containerSet: true, episode: 1, hasEpisode: true},
		{name: "[Commie] Last Exile ~Fam, The Silver Wing~ - 13 [AFF9E530].mkv", group: "Commie", crc: "AFF9E530", container: "mkv", containerSet: true, episode: 13, hasEpisode: true},
		{name: "[Hakugetsu&Speed&MGRT][Dragon_Ball_Z_Battle_of_Gods][BDRIP][BIG5][1280x720].mp4", group: "Hakugetsu&Speed&MGRT", source: "BDRip", container: "mp4", containerSet: true, resolution: "1280x720"},
		{name: "[Hakugetsu&MGRT][Evangelion 3.0 You Can (Not) Redo][480P][V0].mp4", group: "Hakugetsu&MGRT", container: "mp4", containerSet: true, resolution: "480p", version: 0, hasVersion: true},
		{name: "[TV-J] Kidou Senshi Gundam UC Unicorn - episode.02 [BD 1920x1080 h264+AAC(5.1ch JP+EN) +Sub(JP-EN-SP-FR-CH) Chap].mp4", group: "TV-J", source: "BD", audio: "AAC", container: "mp4", containerSet: true, resolution: "1920x1080", episode: 2, hasEpisode: true},
		{name: "[UTW]_Fate_Zero_-_01_[BD][h264-720p_AC3][02A0491D].mkv", group: "UTW", crc: "02A0491D", source: "BD", audio: "AC3", container: "mkv", containerSet: true, resolution: "720p", episode: 1, hasEpisode: true},
		{name: "[UTW-THORA] Evangelion 3.33 You Can (Not) Redo [BD][1080p,x264,flac][F2060CF5].mkv", group: "UTW-THORA", crc: "F2060CF5", source: "BD", audio: "FLAC", container: "mkv", containerSet: true, resolution: "1080p"},
		{name: "[Zero-Raws] Shingeki no Kyojin - 25 END (MBS 1280x720 x264 AAC).mp4", group: "Zero-Raws", audio: "AAC", container: "mp4", containerSet: true, resolution: "1280x720", episode: 25, hasEpisode: true, end: true},
		{name: "Bakemonogatari - 01 (BD 1280x720 AVC AACx2).mp4", source: "BD", audio: "AAC", container: "mp4", containerSet: true, resolution: "1280x720", episode: 1, hasEpisode: true},
		{name: "Evangelion Shin Gekijouban Q (BDrip 1920x1080 x264 FLACx2 5.1ch)-ank.mkv", group: "ank", source: "BDRip", audio: "FLAC", container: "mkv", containerSet: true, resolution: "1920x1080"},
		{name: "Evangelion The New Movie Q (BD 1280x720 AVC AACx2 [5.1+2.0]).mp4", source: "BD", audio: "AAC", container: "mp4", containerSet: true, resolution: "1280x720"},
		{name: "Howl's_Moving_Castle_(2004)_[1080p,BluRay,flac,dts,x264]_-_THORA v2.mkv", group: "THORA", source: "BD", audio: "FLAC", container: "mkv", containerSet: true, resolution: "1080p", version: 2, hasVersion: true},
		{name: "Kotonoha no Niwa (BD 1280x720 AVC AACx3 [5.1+2.0+2.0] Subx3).mp4", source: "BD", audio: "AAC", container: "mp4", containerSet: true, resolution: "1280x720"},
		{name: "Queen's Blade Utsukushiki Toushi-tachi - OVA_01 (BD 1280x720 AVC AAC).mp4", source: "BD", audio: "AAC", container: "mp4", containerSet: true, resolution: "1280x720", episode: 1, hasEpisode: true},
		{name: "【MMZYSUB】★【Golden Time】[24（END）][GB][720P_MP4]", group: "MMZYSUB", resolution: "720p", episode: 24, hasEpisode: true, end: true},
		{name: "[FFF] Futsuu no Joshikousei ga [Locodol] Yatte Mita. - 01 [BAD09C76].mkv", group: "FFF", crc: "BAD09C76", container: "mkv", containerSet: true, episode: 1, hasEpisode: true},
		{name: "[異域字幕組][漆黑的子彈][Black Bullet][11][1280x720][繁体].mp4", group: "異域字幕組", container: "mp4", containerSet: true, resolution: "1280x720", episode: 11, hasEpisode: true},
		{name: "[AoJiaoZero][Mangaka-san to Assistant-san to the Animation] 02 [BIG][X264_AAC][720P].mp4", group: "AoJiaoZero", audio: "AAC", container: "mp4", containerSet: true, resolution: "720p", episode: 2, hasEpisode: true},
		{name: "Vol.01"},
		{name: "[Asenshi] Rozen Maiden 3 - PV [CA57F300].mkv", group: "Asenshi", crc: "CA57F300", container: "mkv", containerSet: true},
		{name: "Mary Bell (DVD) - 01v2 [h-b].mkv", group: "h-b", source: "DVD", container: "mkv", containerSet: true, episode: 1, hasEpisode: true, version: 2, hasVersion: true},
		{name: "Mary Bell (DVD) - 02 [h-b].mkv", group: "h-b", source: "DVD", container: "mkv", containerSet: true, episode: 2, hasEpisode: true},
		{name: "Attack on Titan - Episode 3 - A Dim Light Amid Despair / Humanity's Comeback, Part 1", episode: 3, hasEpisode: true},
		{name: "The Irregular at Magic High School - S01E01- Enrollment Part I.mkv", container: "mkv", containerSet: true, episode: 1, hasEpisode: true},
		{name: "[Mezashite] Aikatsu! ‒ 100 [D035A39F].mkv", group: "Mezashite", crc: "D035A39F", container: "mkv", containerSet: true, episode: 100, hasEpisode: true},
		{name: "DRAMAtical Murder Episode 1 - Data_01_Login", episode: 1, hasEpisode: true},
		{name: "[Triad]_Today_in_Class_5-2_-_04.avi", group: "Triad", container: "avi", containerSet: true, episode: 4, hasEpisode: true},
		{name: "__BLUE DROP 10 (1).avi", container: "avi", containerSet: true, episode: 10, hasEpisode: true},
		{name: "37 [Ruberia]_Death_Note_-_37v2_[FINAL]_[XviD][6FA7D273].avi", crc: "6FA7D273", container: "avi", containerSet: true, episode: 37, hasEpisode: true, version: 2, hasVersion: true},
		{name: "[UTW]_Accel_World_-_EX01_[BD][h264-720p_AAC][3E56EE18].mkv", group: "UTW", crc: "3E56EE18", source: "BD", audio: "AAC", container: "mkv", containerSet: true, resolution: "720p", episode: 1, hasEpisode: true},
		{name: "[HorribleSubs] Tsukimonogatari - (01-04) [1080p].mkv", group: "HorribleSubs", container: "mkv", containerSet: true, resolution: "1080p", episode: 1, hasEpisode: true, rangeStart: 1, rangeEnd: 4, hasRange: true},
		{name: "[Urusai]_Bokura_Ga_Ita_01_[DVD_h264_AC3]_[BFCE1627][Fixed].mkv", group: "Urusai", crc: "BFCE1627", source: "DVD", audio: "AC3", container: "mkv", containerSet: true, episode: 1, hasEpisode: true},
		{name: "[Coalgirls]_White_Album_1-13_(1280×720_Blu-Ray_FLAC)", group: "Coalgirls", source: "BD", audio: "FLAC", resolution: "1280x720", episode: 1, hasEpisode: true, rangeStart: 1, rangeEnd: 13, hasRange: true},
		{name: "[Coalgirls]_Bakemonogatari_OP4a_(1280x720_Blu-Ray_FLAC)_[327A2375].mkv", group: "Coalgirls", crc: "327A2375", source: "BD", audio: "FLAC", container: "mkv", containerSet: true, resolution: "1280x720", episode: 4, hasEpisode: true},
		{name: "[Ruri]No.6 01 [720p][H264][A956075C].mkv", group: "Ruri", crc: "A956075C", container: "mkv", containerSet: true, resolution: "720p", episode: 1, hasEpisode: true},
		{name: "[CH] Sword Art Online Extra Edition Dual Audio [BD 480p][10bitH.264+Vorbis]", group: "CH", source: "BD", audio: "Vorbis", resolution: "480p"},
		{name: "EvoBot.[Watakushi]_Akuma_no_Riddle_-_01v2_[720p][69A307A2].mkv", crc: "69A307A2", container: "mkv", containerSet: true, resolution: "720p", episode: 1, hasEpisode: true, version: 2, hasVersion: true},
		{name: "01 - Land of Visible Pain.mkv", container: "mkv", containerSet: true, episode: 1, hasEpisode: true},
		{name: "Episode 14 Ore no Imouto ga Konnani Kawaii Wake ga Nai. (saison 2) VOSTFR", episode: 14, hasEpisode: true},
		{name: "[Zom-B] Machine-Doll wa Kizutsukanai - 01 - Facing ''Cannibal Candy'' I (kuroi, FFF remux) [B99C8DED].mkv", group: "Zom-B", crc: "B99C8DED", container: "mkv", containerSet: true, episode: 1, hasEpisode: true},
		{name: "The iDOLM@STER 765 Pro to Iu Monogatari.mkv", container: "mkv", containerSet: true},
		{name: "[Yuurisan-Subs]_Darker_than_Black_-_Gemini_of_the_Meteor_-_01v2_[65274FDE].patch.7z", group: "Yuurisan-Subs", crc: "65274FDE", container: "", containerSet: true, episode: 1, hasEpisode: true, version: 2, hasVersion: true},
		{name: "[Coalgirls]_Fate_Zero_OVA3.5_(1280x720_Blu-ray_FLAC)_[5F5AD026].mkv", group: "Coalgirls", crc: "5F5AD026", source: "BD", audio: "FLAC", container: "mkv", containerSet: true, resolution: "1280x720"},
		{name: "[GrimRipper] Koi Kaze [Dual Audio] Ep01 (c13cefe0).mkv", group: "GrimRipper", crc: "C13CEFE0", container: "mkv", containerSet: true, episode: 1, hasEpisode: true},
		{name: "[HorribleSubs] Gintama - 111C [1080p].mkv", group: "HorribleSubs", container: "mkv", containerSet: true, resolution: "1080p", episode: 111, hasEpisode: true},
		{name: "[SpoonSubs]_Hidamari_Sketch_x365_-_04.1_(DVD)[B6CE8458].mkv", group: "SpoonSubs", crc: "B6CE8458", source: "DVD", container: "mkv", containerSet: true},
		{name: "Ep. 01 - The Boy in the Iceberg", episode: 1, hasEpisode: true},
		{name: "[Hatsuyuki]_Kuroko_no_Basuke_S3_-_01_(51)_[720p][10bit][619C57A0].mkv", group: "Hatsuyuki", crc: "619C57A0", container: "mkv", containerSet: true, resolution: "720p", episode: 1, hasEpisode: true},
		{name: "[Elysium]Sora.no.Woto.EP07.5(BD.720p.AAC)[C37580F8].mkv", group: "Elysium", crc: "C37580F8", source: "BD", audio: "AAC", container: "mkv", containerSet: true, resolution: "720p"},
		{name: "[Zurako] Sora no Woto - 07.5 - Drinking Party - Fortress Battle (BD 1080p AAC) [F7DF16F7].mkv", group: "Zurako", crc: "F7DF16F7", source: "BD", audio: "AAC", container: "mkv", containerSet: true, resolution: "1080p"},
		{name: "[Hiryuu] Maji de Watashi ni Koi Shinasai!! - 02 [720].mkv", group: "Hiryuu", container: "mkv", containerSet: true, episode: 2, hasEpisode: true},
		{name: "[Kira-Fansub] Uchuu no Stellvia ep 14 (BD H264 1280x960 24fps AAC) [06EE7355].mkv", group: "Kira-Fansub", crc: "06EE7355", source: "BD", audio: "AAC", container: "mkv", containerSet: true, resolution: "1280x960", episode: 14, hasEpisode: true},
		{name: "[ANE] Yosuga no Sora - Ep01 Preview (Yorihime ver) [BDRip 1080p x264 FLAC].mkv", group: "ANE", source: "BDRip", audio: "FLAC", container: "mkv", containerSet: true, resolution: "1080p", episode: 1, hasEpisode: true},
		{name: "[B-G_&_m.3.3.w]_Myself_Yourself_12.DVD(H.264_DD2.0)_[CB2B37F1].mkv", group: "B-G_&_m.3.3.w", crc: "CB2B37F1", source: "DVD", container: "mkv", containerSet: true, episode: 12, hasEpisode: true},
		{name: "The.Animatrix.08.A.Detective.Story.720p.BluRay.DTS.x264-ESiR.mkv", group: "ESiR", source: "BD", audio: "DTS", container: "mkv", containerSet: true, resolution: "720p"},
		{name: "[DmonHiro] Oreshura #01v2 - The Start Of High School Life Is A War Zone [BD, 720p] [211375E6].mkv", group: "DmonHiro", crc: "211375E6", source: "BD", container: "mkv", containerSet: true, resolution: "720p", episode: 1, hasEpisode: true, version: 2, hasVersion: true},
		{name: "[모에-Raws] Abarenbou Rikishi!! Matsutarou #04 (ABC 1280x720 x264 AAC).mp4", group: "모에-Raws", audio: "AAC", container: "mp4", containerSet: true, resolution: "1280x720", episode: 4, hasEpisode: true},
		{name: "[바카-Raws] Nekomonogatari (Black) #1-4 (BS11 1280x720 x264 AAC).mp4", group: "바카-Raws", audio: "AAC", container: "mp4", containerSet: true, resolution: "1280x720", episode: 1, hasEpisode: true, rangeStart: 1, rangeEnd: 4, hasRange: true},
		{name: "[NinjaPanda] Tiger & Bunny #01 All's well that ends well. (v3, 1080p Hi10P, DA AAC) [4A9AB85F].mkv", group: "NinjaPanda", crc: "4A9AB85F", audio: "AAC", container: "mkv", containerSet: true, resolution: "1080p", episode: 1, hasEpisode: true, version: 3, hasVersion: true},
		{name: "Neko no Ongaeshi - [HQR.remux-DualAudio][NTV.1280x692.h264](0CDC2145).mkv", crc: "0CDC2145", container: "mkv", containerSet: true, resolution: "1280x692"},
		{name: "[ReDone] Memories Off 3.5 - 04 (DVD 10-bit).mkv", group: "ReDone", source: "DVD", container: "mkv", containerSet: true, episode: 4, hasEpisode: true},
		{name: "[FFF] Seirei Tsukai no Blade Dance - SP01 [BD][720p-AAC][F1FF8588].mkv", group: "FFF", crc: "F1FF8588", source: "BD", audio: "AAC", container: "mkv", containerSet: true, resolution: "720p", episode: 1, hasEpisode: true},
		{name: "Byousoku 5 Centimeter [Blu-Ray][1920x1080 H.264][2.0ch AAC][SOFTSUBS]", source: "BD", audio: "AAC", resolution: "1920x1080"},
		{name: "[SubDESU-H] Swing out Sisters Complete Version (720p x264 8bit AC3) [3ABD57E6].mp4", group: "SubDESU-H", crc: "3ABD57E6", audio: "AC3", container: "mp4", containerSet: true, resolution: "720p", complete: true},
		{name: "Cyborg 009 (1968) [TSHS] episode 06 [30C15D62].mp4", group: "TSHS", crc: "30C15D62", container: "mp4", containerSet: true, episode: 6, hasEpisode: true},
		{name: "[Hatsuyuki] Dragon Ball Kai (2014) - 002 (100) [1280x720][DD66AFB7].mkv", group: "Hatsuyuki", crc: "DD66AFB7", container: "mkv", containerSet: true, resolution: "1280x720", episode: 2, hasEpisode: true},
		{name: "[Deep] Tegami Bachi (REVERSE) - Letter Bee - 29 (04) [5203142B].mkv", group: "Deep", crc: "5203142B", container: "mkv", containerSet: true},
		{name: "[FFF] Love Live! The School Idol Movie - PV [D1A15D2C].mkv", group: "FFF", crc: "D1A15D2C", container: "mkv", containerSet: true},
		{name: "[Nishi-Taku] Tamayura ~graduation photo~ Movie Part 1 [BD][720p][98965607].mkv", group: "Nishi-Taku", crc: "98965607", source: "BD", container: "mkv", containerSet: true, resolution: "720p"},
		{name: "[LRL] 1001 Nights (1998) [DVD]", group: "LRL", source: "DVD"},
		{name: "[TardRaws] 0 [640x360].mkv", group: "TardRaws", container: "mkv", containerSet: true, resolution: "640x360"},
		{name: "[FB] Crayon Shin-Chan Movie 2 The Secret of Buri Buri Kingdom [DivX5 AC3] 1994 [852X480] V2.avi", group: "FB", audio: "AC3", container: "avi", containerSet: true, resolution: "852x480", version: 2, hasVersion: true},
		{name: "[Hatsuyuki-Kaitou]_Fairy_Tail_2_-_52_(227)_[720p][10bit][9DF6B8D5].mkv", group: "Hatsuyuki-Kaitou", crc: "9DF6B8D5", container: "mkv", containerSet: true, resolution: "720p", episode: 52, hasEpisode: true},
		{name: "[FBI] Baby Princess 3D Paradise Love 01v0 [BD][720p-AAC][457CC066].mkv", group: "FBI", crc: "457CC066", source: "BD", audio: "AAC", container: "mkv", containerSet: true, resolution: "720p", episode: 1, hasEpisode: true, version: 0, hasVersion: true},
		{name: "[Shinsen-Subs]_Macross_Frontier_-_01b_[4D5EC315].avi", group: "Shinsen-Subs", crc: "4D5EC315", container: "avi", containerSet: true, episode: 1, hasEpisode: true},
		{name: "[NamaeNai] Hidamari Sketch x365 - 09a (DVD) [49874745].mkv", group: "NamaeNai", crc: "49874745", source: "DVD", container: "mkv", containerSet: true, episode: 9, hasEpisode: true},
		{name: "[KLF]_D.Gray-man_04V2.avi", group: "KLF", container: "avi", containerSet: true, episode: 4, hasEpisode: true, version: 2, hasVersion: true},
		{name: "[FaggotryRaws] Bakuman - 01 (NHK E 848x480).mkv", group: "FaggotryRaws", container: "mkv", containerSet: true, resolution: "848x480", episode: 1, hasEpisode: true},
		{name: "[5F] RWBY 14 Forever Fall Part 2 pt-BR.mp4", group: "5F", container: "mp4", containerSet: true},
		{name: "Dragon.Ball.KAI.-.01.-.1080p.BluRay.x264.DHD.mkv", source: "BD", container: "mkv", containerSet: true, resolution: "1080p", episode: 1, hasEpisode: true},
		{name: "[AnimeRG] Ushio to Tora (TV) - 02 [720p] [Xcelent].mkv", group: "AnimeRG", container: "mkv", containerSet: true, resolution: "720p", episode: 2, hasEpisode: true},
		{name: "[Anime"},
		{name: "Gekkan Shoujo Nozaki-kun [HorribleSubs] (1080p)", group: "HorribleSubs", resolution: "1080p"},
		{name: "[BM&T] Toradora! - 07v2 - Pool Opening [720p Hi10 ] [BD] [8F59F2BA]", group: "BM&T", crc: "8F59F2BA", source: "BD", resolution: "720p", episode: 7, hasEpisode: true, version: 2, hasVersion: true},
		{name: "[EveTaku] AKB0048 Vol.03 - Making of Kibou-ni-Tsuite Music Video (BDRip 1080i H.264-Hi10P FLAC)[C09462E2]", group: "EveTaku", crc: "C09462E2", source: "BDRip", audio: "FLAC", resolution: "1080i"},
		{name: "[DmonHiro] Magi - The Labyrinth Of Magic - Vol.1v2 (BD, 720p)", group: "DmonHiro", source: "BD", resolution: "720p", version: 2, hasVersion: true},
		{name: "[tlacatlc6] Natsume Yuujinchou Shi Vol. 1v2 & Vol. 2 (BD 1280x720 x264 AAC)", group: "tlacatlc6", source: "BD", audio: "AAC", resolution: "1280x720", version: 2, hasVersion: true},
		{name: "[Tsundere] Hyouka - 01v2-04 [BDRip h264 1920x1080 10bit FLAC]", group: "Tsundere", source: "BDRip", audio: "FLAC", resolution: "1920x1080", episode: 1, hasEpisode: true, rangeStart: 1, rangeEnd: 4, hasRange: true, version: 2, hasVersion: true},
		{name: "[Doki] Nogizaka Haruka no Himitsu - Purezza - 01v2-03v2 (1280x720 h264 AAC)", group: "Doki", audio: "AAC", resolution: "1280x720", episode: 1, hasEpisode: true, rangeStart: 1, rangeEnd: 3, hasRange: true, version: 2, hasVersion: true},
		{name: "Fairy Tail - S06E32 - Tartaros Arc Iron Fist of the Fire Dragon [Episode 83]", episode: 32, hasEpisode: true},
		{name: "Noragami - S02E06 - What Must Be Done [Episode 6]", episode: 6, hasEpisode: true},
		{name: "[Harunatsu] Classroom Crisis - Vol.1 [BD 720p-AAC]", group: "Harunatsu", source: "BD", audio: "AAC", resolution: "720p"},
		{name: "[GS] Classroom Crisis Vol.1&2 (BD 1080p 10bit FLAC)", group: "GS", source: "BD", audio: "FLAC", resolution: "1080p"},
		{name: "[Infantjedi] Norn9 - Norn + Nonetto - 12", group: "Infantjedi", episode: 12, hasEpisode: true},
		{name: "Dragon_Ball_Z_Movies_8_&_10_[720p,BluRay,DTS,x264]_-_THORA", group: "THORA", source: "BD", audio: "DTS", resolution: "720p"},
		{name: "[HorribleSubs] Momokuri - 01+02 [720p]", group: "HorribleSubs", resolution: "720p", episode: 1, hasEpisode: true, rangeStart: 1, rangeEnd: 2, hasRange: true},
		{name: "[(´• ω •`)] Nintama Rantarou - S23E1821 - Buddhist Priest-sama is a Ninja.mkv", group: "(´• ω •`)", episode: 1821, hasEpisode: true},
		{name: "[Judas] Aharen-san wa Hakarenai - S01E06v2.mkv", group: "Judas", episode: 6, hasEpisode: true, version: 2, hasVersion: true},
		{name: "[0x539] Somali and the Forest Spirit - S01E01 (WEB 1080p Hi10P AAC) [BB7C6531].mkv", group: "0x539", crc: "BB7C6531", audio: "AAC", resolution: "1080p", episode: 1, hasEpisode: true},
	}
	for _, tc := range cases {
		got := Parse(tc.name)
		if tc.group != "" && got.Fansub != tc.group && got.Group != tc.group {
			t.Errorf("Parse(%q): group = fansub %q / group %q, want %q", tc.name, got.Fansub, got.Group, tc.group)
		}
		if tc.crc != "" && got.CRC32 != tc.crc {
			t.Errorf("Parse(%q): CRC32 = %q, want %q", tc.name, got.CRC32, tc.crc)
		}
		if tc.source != "" && got.Source != tc.source {
			t.Errorf("Parse(%q): Source = %q, want %q", tc.name, got.Source, tc.source)
		}
		if tc.audio != "" && got.Audio != tc.audio {
			t.Errorf("Parse(%q): Audio = %q, want %q", tc.name, got.Audio, tc.audio)
		}
		if tc.containerSet && got.Container != tc.container {
			t.Errorf("Parse(%q): Container = %q, want %q", tc.name, got.Container, tc.container)
		}
		if tc.resolution != "" && got.Resolution != tc.resolution {
			t.Errorf("Parse(%q): Resolution = %q, want %q", tc.name, got.Resolution, tc.resolution)
		}
		if tc.hasEpisode && got.Episode != tc.episode {
			t.Errorf("Parse(%q): Episode = %d, want %d", tc.name, got.Episode, tc.episode)
		}
		if tc.hasRange && (got.EpisodeRangeStart != tc.rangeStart || got.EpisodeRangeEnd != tc.rangeEnd || !got.Batch) {
			t.Errorf("Parse(%q): range = %d..%d batch=%v, want %d..%d batch=true", tc.name, got.EpisodeRangeStart, got.EpisodeRangeEnd, got.Batch, tc.rangeStart, tc.rangeEnd)
		}
		if tc.hasVersion && got.Version != tc.version {
			t.Errorf("Parse(%q): Version = %d, want %d", tc.name, got.Version, tc.version)
		}
		if tc.uncensored && !got.Uncensored {
			t.Errorf("Parse(%q): Uncensored = false, want true", tc.name)
		}
		if tc.complete && !got.Complete {
			t.Errorf("Parse(%q): Complete = false, want true", tc.name)
		}
		if tc.end && !got.End {
			t.Errorf("Parse(%q): End = false, want true", tc.name)
		}
	}
}

// TestParseRussianAndEdgeCases exercises Russian/Cyrillic names, unicode
// brackets, release names with groups/CRC/sources/audio/ranges and weird input.
func TestParseRussianAndEdgeCases(t *testing.T) {
	cases := []struct {
		name string
		want Info
	}{
		{
			name: "[Fansub] Название - 01 (1080p) [ABCD1234].mkv",
			want: Info{
				Quality: "1080p", Resolution: "1080p", Fansub: "Fansub", CRC32: "ABCD1234",
				Container: "mkv", Episode: 1,
			},
		},
		{
			name: "[Group] Series S01E02 [720p][HEVC][A1B2C3D4].mkv",
			want: Info{
				Quality: "720p", Codec: "HEVC", Resolution: "720p", Fansub: "Group",
				CRC32: "A1B2C3D4", Container: "mkv", Season: 1, Episode: 2,
			},
		},
		{
			name: "[Группа]_Сериал_01-12_(1080p)_[WEB-DL]_[FLAC]_[DEADBEEF].mkv",
			want: Info{
				Quality: "1080p", Resolution: "1080p", Source: "WEB-DL", Audio: "FLAC",
				Fansub: "Группа", CRC32: "DEADBEEF", Container: "mkv",
				Episode: 1, EpisodeRangeStart: 1, EpisodeRangeEnd: 12, Batch: true,
			},
		},
		{
			name: "[Anime] Show 01~12 [1080p].mkv",
			want: Info{
				Quality: "1080p", Resolution: "1080p", Fansub: "Anime", Container: "mkv",
				Episode: 1, EpisodeRangeStart: 1, EpisodeRangeEnd: 12, Batch: true,
			},
		},
		{
			name: "Show - S01E01-E03 (720p) [x265].mkv",
			want: Info{
				Quality: "720p", Codec: "HEVC", Resolution: "720p", Container: "mkv",
				Season: 1, Episode: 1, EpisodeRangeStart: 1, EpisodeRangeEnd: 3, Batch: true,
			},
		},
		{
			name: "Show - S01E01-S01E03 (720p).mkv",
			want: Info{
				Quality: "720p", Resolution: "720p", Container: "mkv",
				Season: 1, Episode: 1, EpisodeRangeStart: 1, EpisodeRangeEnd: 3, Batch: true,
			},
		},
		{
			name: "Show - S01E04v2 [720p].mkv",
			want: Info{
				Quality: "720p", Resolution: "720p", Container: "mkv",
				Season: 1, Episode: 4, Version: 2,
			},
		},
		{
			name: "Show - 05v2 [1080p][DDP5.1][AAC].mkv",
			want: Info{
				Quality: "1080p", Resolution: "1080p", Audio: "EAC3", Container: "mkv",
				Episode: 5, Version: 2,
			},
		},
		{
			name: "Title - 05 (Batch) [1080p].mkv",
			want: Info{
				Quality: "1080p", Resolution: "1080p", Container: "mkv",
				Episode: 5, Batch: true,
			},
		},
		{
			name: "Title - 01+02 [720p] Complete.mkv",
			want: Info{
				Quality: "720p", Resolution: "720p", Container: "mkv",
				Episode: 1, EpisodeRangeStart: 1, EpisodeRangeEnd: 2, Batch: true, Complete: true,
			},
		},
		{
			name: "[Fansub] Title 13 END (Uncensored) [1080p] x264-RLS.mkv",
			want: Info{
				Quality: "1080p", Codec: "AVC", Resolution: "1080p", Fansub: "Fansub",
				Group: "RLS", Container: "mkv", Episode: 13, End: true, Uncensored: true,
			},
		},
		{
			name: "Фильм.2024.1080p.WEBRip.x264.AC3.Без цензуры.Дубляж.mkv",
			want: Info{
				Quality: "1080p", Codec: "AVC", VoiceStudio: "Дубляж", Resolution: "1080p",
				Source: "WEBRip", Audio: "AC3", Container: "mkv", Uncensored: true,
			},
		},
		{
			name: "[LostFilm] Сериал.Сезон 3.Серия 7.1080p.WEB-DL.Opus.mkv",
			want: Info{
				Quality: "1080p", VoiceStudio: "LostFilm", Resolution: "1080p", Source: "WEB-DL",
				Audio: "Opus", Fansub: "LostFilm", Container: "mkv", Season: 3, Episode: 7,
			},
		},
		{
			name: "Сериал (2022) Saison 2 — Серия 4 — 1080p — MP3 — [Eng Sub]",
			want: Info{
				Quality: "1080p", Resolution: "1080p", Audio: "MP3", Season: 2, Episode: 4,
			},
		},
		{
			name: "【MMZYSUB】★【Golden Time】[24（END）][GB][720P_MP4]",
			want: Info{
				Quality: "720p", Resolution: "720p", Fansub: "MMZYSUB", Episode: 24, End: true,
			},
		},
		{
			name: "「K」 Image - 02 (BD 1920x1080 AVC AAC).mp4",
			want: Info{
				Quality: "Auto", Codec: "AVC", Resolution: "1920x1080", Source: "BD",
				Audio: "AAC", Container: "mp4", Episode: 2,
			},
		},
		{
			name: "[[Zero-Raws] Shingeki no Kyojin - 05 (MBS 1280x720 x264 AAC).mp4",
			want: Info{
				Quality: "Auto", Codec: "AVC", Resolution: "1280x720", Audio: "AAC",
				Fansub: "Zero-Raws", Container: "mp4", Episode: 5,
			},
		},
		{
			name: "Show.Name.1x03.1080p.WEB-DL.DDP5.1.H.264-GROUP.mkv",
			want: Info{
				Quality: "1080p", Codec: "AVC", Resolution: "1080p", Source: "WEB-DL",
				Audio: "EAC3", Group: "GROUP", Container: "mkv", Season: 1, Episode: 3,
			},
		},
		{
			name: "Movie.2020.2160p.BluRay.REMUX.DV.HDR.TrueHD.7.1.Atmos-GROUP.mkv",
			want: Info{
				Quality: "4K_DV", Resolution: "2160p", Source: "BD",
				Audio: "TrueHD", Group: "GROUP", Container: "mkv",
			},
		},
		{
			name: "Movie.2019.1080p.BDREMUX.AAC.mp4",
			want: Info{
				Quality: "1080p", Resolution: "1080p", Source: "BD", Audio: "AAC", Container: "mp4",
			},
		},
		{
			name: "Old.Movie.1999.DVDSCR.XviD.AC3.avi",
			want: Info{
				Quality: "SD", Source: "DVD", Audio: "AC3", Container: "avi",
			},
		},
		{
			name: "Show.S02E03.1080i.HDTV.MP3.ts",
			want: Info{
				Quality: "Auto", Resolution: "1080i", Source: "HDTV", Audio: "MP3",
				Container: "ts", Season: 2, Episode: 3,
			},
		},
		{
			name: "Show.S01E01-E02.WEB.mkv",
			want: Info{
				Quality: "Auto", Source: "WEB", Container: "mkv",
				Season: 1, Episode: 1, EpisodeRangeStart: 1, EpisodeRangeEnd: 2, Batch: true,
			},
		},
		{
			name: "[SubsPlease] Anime - 12 (1080p) [A1B2C3D4].mkv",
			want: Info{
				Quality: "1080p", Resolution: "1080p", Fansub: "SubsPlease",
				CRC32: "A1B2C3D4", Container: "mkv", Episode: 12,
			},
		},
		{
			name: "[Русский Фансаб] Сериал - 07v3 (720p) [a1b2c3d4].mkv",
			want: Info{
				Quality: "720p", Resolution: "720p", Fansub: "Русский Фансаб",
				CRC32: "A1B2C3D4", Container: "mkv", Episode: 7, Version: 3,
			},
		},
		{
			name: "Сериал.Сезон 1.Серия 1-12.720p.Кубик в Кубе.WEBRip.Rus Sub.mkv",
			want: Info{
				Quality: "720p", VoiceStudio: "Кубик в Кубе", HasRUSubs: true, Resolution: "720p",
				Source: "WEBRip", Container: "mkv", Season: 1, Episode: 1,
				EpisodeRangeStart: 1, EpisodeRangeEnd: 12, Batch: true,
			},
		},
		{
			name: "Фильм 2021 4K HDR10 WEB-DL DTS-HD.MA 7.1 HEVC.mkv",
			want: Info{
				Quality: "4K_HDR", Codec: "HEVC", Resolution: "4K", Source: "WEB-DL",
				Audio: "DTS", Container: "mkv",
			},
		},
		{
			name: "Фильм 2021 UHD BDRip AV1 FLAC.mkv",
			want: Info{
				Quality: "4K", Codec: "AV1", Resolution: "4K", Source: "BDRip",
				Audio: "FLAC", Container: "mkv",
			},
		},
		{
			name: "No.Extension.1080p.WEB-DL",
			want: Info{Quality: "1080p", Resolution: "1080p", Source: "WEB-DL"},
		},
		{
			name: "",
			want: Info{Quality: "Auto"},
		},
		{
			name: "   ",
			want: Info{Quality: "Auto"},
		},
		{
			name: "[",
			want: Info{Quality: "Auto"},
		},
		{
			name: "[Anime",
			want: Info{Quality: "Auto"},
		},
		{
			name: "(([[{{【",
			want: Info{Quality: "Auto"},
		},
		{
			name: "[](){}【】",
			want: Info{Quality: "Auto"},
		},
		{
			name: ".mkv",
			want: Info{Quality: "Auto"},
		},
		{
			name: "mkv",
			want: Info{Quality: "Auto"},
		},
	}
	for _, tc := range cases {
		got := Parse(tc.name)
		if got != tc.want {
			t.Errorf("Parse(%q)\n got  %+v\n want %+v", tc.name, got, tc.want)
		}
	}
}

func FuzzParse(f *testing.F) {
	seeds := []string{
		"[Fansub] Title - 01 (1080p) [ABCD1234].mkv",
		"[Group] Title S01E02 [720p][HEVC][CRC]",
		"[TaigaSubs]_Toradora!_(2008)_-_01v2_-_Tiger_and_Dragon_[1280x720_H.264_FLAC][1234ABCD].mkv",
		"Сериал.Сезон 2.Серия 5.720p.Кубик в Кубе.Rus Eng Sub",
		"Dune.Part.Two.2024.2160p.UHD.BluRay.Remux.DV.HDR.HEVC.DTS-HD.MA.7.1-Example",
		"Show - S01E01-E03 [1080p]",
		"Show 01~12 Batch.mkv",
		"【MMZYSUB】★【Golden Time】[24（END）][GB][720P_MP4]",
		"[[Zero-Raws] Shingeki no Kyojin - 05 (MBS 1280x720 x264 AAC).mp4",
		"フィルム 1080p [日本語]",
		"",
		"[",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, name string) {
		a := Parse(name)
		b := Parse(name)
		if a != b {
			t.Fatalf("Parse(%q) is not deterministic: %+v vs %+v", name, a, b)
		}
		switch a.Quality {
		case "4K_DV", "4K_HDR", "4K", "1080p", "720p", "SD", "Auto":
		default:
			t.Fatalf("Parse(%q): unexpected Quality %q", name, a.Quality)
		}
		switch a.Codec {
		case "", "HEVC", "AVC", "AV1":
		default:
			t.Fatalf("Parse(%q): unexpected Codec %q", name, a.Codec)
		}
		if a.Episode < 0 || a.Season < 0 || a.Version < 0 {
			t.Fatalf("Parse(%q): negative numbers %+v", name, a)
		}
		if a.EpisodeRangeStart < 0 || a.EpisodeRangeEnd < 0 {
			t.Fatalf("Parse(%q): negative range %+v", name, a)
		}
		if a.EpisodeRangeStart > 0 && a.EpisodeRangeEnd < a.EpisodeRangeStart {
			t.Fatalf("Parse(%q): inverted range %+v", name, a)
		}
	})
}
