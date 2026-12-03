package main

import (
	"sort"
	"strings"
	"sync"
)

// 规范标签：BOOTH 的原始标签写法很乱（日文 / 英文 / 中文、平假名片假名、同义词，还混着模型名和「VRChat」这种没用的词），
// 这里把常见的整理成中文规范标签并分组，供「标签」页浏览和筛选。
//
// 每行：分组|中文名|BOOTH 标签写法（逗号分隔，折叠后完全相同才算）|标题和商品名里的关键词（子串，可空）
//   - 折叠：全角半角统一、大小写统一、平假名当片假名（见 foldText），所以「ねこみみ」「ネコミミ」写一个就行；
//   - 「功能」分组的关键词还会在商品介绍里找（lilToon、PhysBone 这类写法很固定）；
//   - 颜色只认标签，不看标题（标题里的颜色多半是配色选项，不准）。
// 没对上的原始标签进「其他」分组（本地至少 3 个素材在用的才列出）。

var tagGroupOrder = []string{"素材", "风格", "服装", "外观", "颜色", "饰品", "功能", "体型", "平台", "季节", "主题"}

const tagDictText = `
素材|发型|髪型,ヘア,ヘアー,髪,ヘアスタイル,髪の毛,ヘアモデル,髪モデル,hair,hairstyle,3dヘアモデル,vrc hair,3dヘア,アバターヘアー,髪型セット,haircut|ヘアモデル,髪型,ヘアスタイル
素材|眼睛贴图|eyetexture,eye texture,アイテクスチャ,アイテクスチャー,瞳テクスチャ,瞳テクスチャー,目テクスチャ,目,瞳,eye,eyes,eye tex,eyetextures,eye textures,eyes texture,eyestextures,eyes set,eye texture set,眼,eye set,eyeset,eyestexture,eye texture pack,eyeテクスチャー,曈|アイテクスチャ,瞳テクスチャ,目テクスチャ
素材|妆容贴图|makeuptexture,makeup texture,メイクテクスチャ,メイクテクスチャー,メイクアップテクスチャ,make up,メイクアップ,make,フェイステクスチャ,face texture,make up texture,makeup set,顔,フェイス,makeup textures,makeup tex,に化粧|メイクテクスチャ,メイクアップテクスチャ,フェイステクスチャ
素材|皮肤贴图|body texture,skin texture,skintexture,肌,skin,body,ボディテクスチャ,ボディテクスチャー,肌テクスチャ,bodytexture,肌マテリアル,スキン,body skin,肌(体),ミルクスキン|ボディテクスチャ,肌テクスチャ
素材|贴图材质|テクスチャ,テクスチャー,3dテクスチャ,3dテクスチャー,textures,material,マテリアル,テクスチャ素材,materials,hair texture,3d用テクスチャ,3dtexture,3d texture,texture3d,テクスチャ-,ノーマルマップ,normal map|テクスチャ素材
素材|动作动画|アニメーション,モーション,animation,motion,アニメーション素材,モーション素材,animations,ポーズアニメーション|モーション,アニメーション素材,モーション素材
素材|世界|ワールド,vrchatワールド,world,ワールド素材,ワールドアセット,world asset|ワールド
素材|天空盒|skybox,スカイボックス|スカイボックス
素材|机关 Gimmick|ギミック,gimmick,アバターギミック,vrchatギミック,ギミック付き,ギミック付きアイテム,vrc ギミック,vrcギミック,ギミックあり,ギミック付|ギミック

风格|可爱|かわいい,可愛い,カワイイ,cute,kawaii,可爱,きゃわ,萌え,キュート,可愛さ,かわい,かわいい系,kawai,lovely|
风格|酷|かっこいい,カッコいい,格好いい,クール,cool,帅气,酷,かっこかわいい|
风格|少女|ガーリー,girly,女の子らしい,乙女,少女,女の子|ガーリー
风格|性感|セクシー,sexy,性感,えっち,エッチ,色っぽい,妖艶,大人セクシー,セクシー衣装|セクシー
风格|暗黑|ダーク,dark,闇,ダークファンタジー|ダーク
风格|休闲|カジュアル,casual,休闲,カジュアルコーデ|カジュアル
风格|街头|ストリート,street,街头,ストリート系,streetwear,ストリートファッション,アーバン,urban,ストリートウェア|ストリート
风格|奇幻|ファンタジー,fantasy,幻想,奇幻,幻想的|ファンタジー
风格|哥特|ゴシック,ゴス,gothic,goth,哥特|ゴシック
风格|哥特萝莉|ゴスロリ,ゴシックロリータ,gothic lolita|ゴスロリ
风格|洛丽塔|ロリィタ,ロリータ,lolita,甘ロリ,クラロリ|ロリィタ,甘ロリ
风格|优雅|エレガント,elegant,上品,优雅,シック,chic|エレガント
风格|自然|ナチュラル,natural|ナチュラル
风格|森女|森ガール|森ガール
风格|梦幻可爱|ゆめかわ,ゆめかわいい,夢かわいい,yumekawaii|ゆめかわ
风格|病娇可爱|やみかわ,やみかわいい,病みかわいい,病みかわ,病み|やみかわ,病みかわ
风格|地雷系|地雷系,地雷,地雷女,地雷系女子,jiraikei,zirai,地雷女子,地雷服,地雷風,地雷量産,地雷量産系,地雷量産風|地雷系
风格|量产型|量産型,量産,量産系,量産風,地雷量産,地雷量産系,地雷量産風|量産型
风格|病娇|メンヘラ,ヤンデレ,yandere,menhera|メンヘラ,ヤンデレ
风格|简约|シンプル,simple,minimal,ミニマル|シンプル
风格|清纯|清楚,清楚系,清楚系女子,pure|清楚系
风格|古典|クラシカル,クラシック,classical,classic|クラシカル
风格|复古|レトロ,retro,ヴィンテージ,vintage,昭和,昭和レトロ,ノスタルジック,平成,平成レトロ|レトロ,ヴィンテージ
风格|大正浪漫|大正ロマン,大正|大正ロマン
风格|和风|和風,和,japanese,和柄,和モダン,japan|和風
风格|中华风|中華,チャイナ,中華風,chinese,中国風|中華
风格|韩系|韓国,韓国風,korean,オルチャン|韓国
风格|民族风|エスニック,ethnic,民族衣装|エスニック
风格|西部牛仔|ウエスタン,western,カウボーイ,cowboy|ウエスタン,カウボーイ
风格|科幻|sf,sci-fi,scifi,近未来,未来,futuristic|近未来
风格|赛博朋克|サイバーパンク,サイバー,cyberpunk,cyber|サイバー
风格|机甲|メカ,mecha,メカニカル,機械,ロボット,robot,メカ少女|メカ
风格|机能风|テックウェア,techwear,タクティカル,tactical,機能性|テックウェア,タクティカル
风格|军装|ミリタリー,military,軍服,軍装|ミリタリー,軍服
风格|朋克|パンク,punk|パンク
风格|Grunge|grunge,グランジ|グランジ
风格|Emo|emo,エモ,エモい|エモい
风格|摇滚|ロック,rock,バンド|
风格|蒸汽朋克|スチームパンク,steampunk|スチームパンク
风格|末日废土|ポストアポカリプス,終末,廃墟,荒廃|ポストアポカリプス,終末
风格|故障风|グリッチ,glitch|グリッチ
风格|霓虹|ネオン調,ネオンサイン,蛍光|ネオン
风格|运动|スポーティ,スポーツ,sporty,sports,スポーティー|スポーティ
风格|学院|スクール,school,学生,student,学校,アカデミック,jk,学園,女子高生,プレッピー,preppy|
风格|上班族|オフィス,office,ol,ビジネス|オフィス
风格|正装|フォーマル,formal,礼装,ドレスアップ,正装|フォーマル
风格|奢华|ゴージャス,gorgeous,ラグジュアリー,luxury,高級感|ゴージャス
风格|甜美|スウィート,スイート,sweet,甘め|
风格|蓬松|ふわふわ,もこもこ,fluffy,ふわもこ|ふわふわ,もこもこ
风格|慵懒|ゆるかわ,ゆるい,ダウナー,downer,気だるげ|ゆるかわ,ダウナー
风格|元气|元気,ポップ,pop,カラフル|ポップ
风格|神秘|ミステリアス,mysterious,神秘的|ミステリアス
风格|神圣|神秘,神聖,宗教,holy,教会|神聖
风格|空灵|儚い,エーテル,透明感,ethereal|儚い
风格|闪亮|キラキラ,きらきら,sparkle,sparkly,ラメ|キラキラ
风格|金属感|メタル,metal,メタリック,metallic|メタリック
风格|恐怖|ホラー,horror,ゾンビ,zombie|ホラー,ゾンビ
风格|猎奇|グロ,グロテスク,grotesque,猟奇,血,流血|
风格|搞笑|ネタ,ジョーク,joke,funny,おもしろ,ネタ枠,面白|
风格|中二|中二病,厨二,厨二病|中二病,厨二
风格|日常|日常,普段着,私服,デイリー,daily,日常服|普段着,日常服
风格|实穿系|リアルクローズ,リアクロ,3dリアルクローズ,real clothes|リアルクローズ,リアクロ
风格|亚文化|サブカル,サブカルチャー,subculture|サブカル
风格|Y2K|y2k|y2k
风格|R18|r18,r-18,nsfw,成人向け,pussy,おまんこ|r18,r-18
风格|居家|部屋着,ルームウェア,おうち,cozy,roomwear,homewear,home wear,loungewear,居心地の良い,comfy|ルームウェア
风格|偶像|アイドル,idol|アイドル
风格|辣妹|ギャル,gyaru,黒ギャル,白ギャル|ギャル
风格|太妹|ヤンキー,不良,スケバン|ヤンキー,スケバン
风格|大小姐|お嬢様,令嬢|お嬢様
风格|公主|プリンセス,princess,姫|プリンセス
风格|大姐姐|お姉さん,大人っぽい,お姉さん系,大人|お姉さん
风格|小恶魔|小悪魔|小悪魔
风格|魔法少女|魔法少女,魔女っ子|魔法少女
风格|魔女|魔女,witch|魔女
风格|天使|天使,エンジェル,angel,天使界隈|天使
风格|恶魔|悪魔,デビル,devil,demon|悪魔
风格|魅魔|サキュバス,succubus,淫魔|サキュバス
风格|吸血鬼|吸血鬼,ヴァンパイア,vampire|ヴァンパイア,吸血鬼
风格|妖精|妖精,フェアリー,fairy|妖精,フェアリー
风格|僵尸|キョンシー,jiangshi|キョンシー
风格|忍者|忍者,くノ一,ninja|忍者,くノ一
风格|武士|侍,武士,samurai|
风格|骑士|騎士,ナイト,knight|騎士
风格|战斗|バトル,戦闘,battle,戦闘服|戦闘服
风格|巫女|巫女|巫女
风格|修女|シスター,修道女,nun,修道服,sister|修道服,シスター
风格|女仆|メイド,maid,女仆|メイド
风格|兔女郎|バニー,バニーガール,bunny,逆バニー,bunnygirl,bunny girl|バニー
风格|护士|ナース,nurse|ナース
风格|警察|ポリス,警察,police,婦警|ポリス
风格|cosplay|コスプレ,cosplay,コス|コスプレ
风格|中性|ユニセックス,unisex,中性,ジェンダーレス|
风格|男性向|メンズ,男性,男の子,男性向け,mens,男性アバター|メンズ
风格|男孩风|ボーイッシュ,boyish|ボーイッシュ
风格|kemono|ケモノ,けもの,kemono,獣人,furry,ファーリー|ケモノ
风格|写实|リアル,realistic,実写,セミリアル|
风格|动漫|アニメ,anime,アニメ調,トゥーン,toon|アニメ調
风格|像素|ドット絵,ピクセル,pixel,pixelart|ドット絵
风格|低多边形|ローポリ,lowpoly,low poly|ローポリ
风格|艺术|アート,art,アーティスティック|
风格|萌系角色|マスコット,mascot,ゆるキャラ|マスコット

服装|连衣裙|ワンピース,one-piece,ドレス,dress,连衣裙,onepiece|ワンピース,ドレス
服装|迷你连衣裙|ミニワンピ,ミニワンピース,ミニドレス|ミニワンピ,ミニドレス
服装|长裙礼服|ロングドレス,イブニングドレス,ガウン,gown|ロングドレス
服装|针织连衣裙|ニットワンピ,ニットワンピース|ニットワンピ
服装|背带裙|ジャンパースカート,ジャンスカ,サロペットスカート|ジャンパースカート,ジャンスカ
服装|吊带裙|キャミワンピ,キャミワンピース,スリップドレス|キャミワンピ
服装|婚纱|ウェディングドレス,wedding dress|ウェディングドレス
服装|裙子|スカート,skirt,ミニスカート,プリーツスカート,ロングスカート,タイトスカート,フレアスカート,skirts,フリルスカート|スカート
服装|迷你裙|ミニスカート,ミニスカ,miniskirt|ミニスカ
服装|百褶裙|プリーツスカート,プリーツ,pleated skirt|プリーツ
服装|长裙|ロングスカート,マキシスカート,long skirt|ロングスカート
服装|包臀裙|タイトスカート,ペンシルスカート|タイトスカート
服装|格子裙|チェックスカート,チェック柄スカート|チェックスカート
服装|短裤|ショートパンツ,短パン,ショーパン,shorts,ホットパンツ,ハーフパンツ,dolphin pants,ドルフィンパンツ|ショートパンツ,ショーパン,短パン,ハーフパンツ
服装|长裤|パンツ,ズボン,pants,ワイドパンツ,カーゴパンツ,スラックス,スキニー,ジョガーパンツ|ワイドパンツ,カーゴパンツ,スラックス,ジョガーパンツ
服装|阔腿裤|ワイドパンツ,バギーパンツ,wide pants|ワイドパンツ,バギーパンツ
服装|工装裤|カーゴパンツ,cargo pants,カーゴ|カーゴパンツ
服装|运动裤|スウェットパンツ,ジョガーパンツ,トラックパンツ|スウェットパンツ
服装|牛仔|デニム,denim,ジーンズ,ジーパン,jeans,ダメージジーンズ,jean,デニムパンツ|デニム,ジーンズ,ジーパン
服装|背带裤|サロペット,オーバーオール,overalls|サロペット,オーバーオール
服装|连体衣|オールインワン,ジャンプスーツ,jumpsuit,つなぎ|オールインワン,ジャンプスーツ
服装|衬衫|シャツ,shirt,ブラウス,blouse,ワイシャツ,shirts|シャツ,ブラウス
服装|宽大衬衫|オーバーサイズシャツ,彼シャツ,ビッグシャツ|彼シャツ,ビッグシャツ
服装|夏威夷衫|アロハシャツ,アロハ,aloha|アロハ
服装|Polo 衫|ポロシャツ,polo|ポロシャツ
服装|T恤|tシャツ,t-shirt,tee,ロンt,ビッグt,tshirt,t shirt|tシャツ,ロンt
服装|卫衣|パーカー,パーカ,フーディー,hoodie,スウェット,トレーナー,sweatshirt,parka|パーカー,フーディー,スウェット,トレーナー
服装|针织|ニット,knit,セーター,sweater,カーディガン,cardigan,wool,ウール|ニット,セーター,カーディガン
服装|挖空毛衣|例のセーター,open chest sweater,open back sweater|例のセーター
服装|开衫|カーディガン,cardigan|カーディガン
服装|高领|タートルネック,ハイネック,turtleneck,タートル|タートルネック,ハイネック
服装|马甲|ベスト,vest,ジレ,ニットベスト|ジレ,ニットベスト
服装|夹克外套|ジャケット,jacket,コート,coat,アウター,上着,ブルゾン,ジャンパー,outer,outerwear,モッズコート|ジャケット,コート,アウター,ブルゾン
服装|皮夹克|レザージャケット,ライダース,ライダースジャケット,leather jacket|レザージャケット,ライダース
服装|棒球服|スタジャン,スカジャン,ma-1,ボンバージャケット,フライトジャケット|スタジャン,スカジャン,ma-1
服装|羽绒服|ダウン,ダウンジャケット,ダウンコート,パファー|ダウンジャケット,ダウンコート
服装|长大衣|ロングコート,トレンチコート,チェスターコート,ダッフルコート|ロングコート,トレンチ,ダッフル
服装|毛皮外套|ファーコート,ファージャケット|ファーコート
服装|西装|スーツ,suit,ブレザー,blazer,テーラードジャケット|スーツ,ブレザー
服装|燕尾服|燕尾服,タキシード,tuxedo,テールコート|燕尾服,タキシード
服装|露脐上衣|クロップド,クロップトップ,crop top,へそ出し,ショート丈,croptop|クロップド,へそ出し
服装|背心吊带|タンクトップ,キャミソール,キャミ,tanktop,camisole|タンクトップ,キャミソール
服装|抹胸|チューブトップ,ベアトップ,tube top,ビスチェ,bustier|チューブトップ,ベアトップ,ビスチェ
服装|露背|背中見せ,背中開き,バックレス,backless|背中開き
服装|挂脖|ホルターネック,halterneck|ホルターネック
服装|无袖|ノースリーブ,sleeveless,袖なし|ノースリーブ
服装|长袖|長袖,sleeves,sleeve,long sleeve,ロングスリーブ,longsleeve,long sleeves|長袖
服装|短袖|半袖,short sleeve,short sleeves|
服装|露肩|オフショル,オフショルダー,off-shoulder,肩出し,肩見せ,off shoulder,offshoulder|オフショル,肩出し
服装|宽松|オーバーサイズ,oversized,ビッグシルエット,ゆったり,オーバーフィット,overfit|オーバーサイズ,ビッグシルエット
服装|萌袖|萌え袖,オーバースリーブ,萌袖|萌え袖
服装|泡泡袖|パフスリーブ,パフ袖,puff sleeve|パフスリーブ
服装|泳装|水着,swimsuit,スイムウェア,swimwear,泳装,mizugi,フリル水着,かわいい水着,セクシー水着|水着
服装|比基尼|ビキニ,bikini,マイクロビキニ,ビキニ水着,レースビキニ|ビキニ
服装|连体泳衣|ワンピース水着,モノキニ|ワンピース水着
服装|学校泳衣|スク水,スクール水着,旧スク|スク水,スクール水着
服装|竞速泳衣|競泳水着,競泳|競泳水着
服装|防晒衣|ラッシュガード,rash guard|ラッシュガード
服装|校服|制服,学生服,school uniform,uniform,schooluniform,校服|制服,学生服
服装|水手服|セーラー服,セーラー,sailor|セーラー
服装|体操服|体操服,ブルマ,体操着,gym uniform|体操服,ブルマ
服装|女仆装|メイド服,maid dress,クラシカルメイド|メイド服
服装|和服|着物,和服,振袖,袴,kimono,羽織,和装,wafuku|着物,振袖,和装
服装|浴衣|浴衣,yukata,甚平|浴衣,甚平
服装|羽织|羽織,haori|羽織
服装|袴|袴,hakama|袴
服装|巫女服|巫女服,巫女装束|巫女服
服装|旗袍|チャイナドレス,チャイナ服,旗袍,qipao,cheongsam,china dress,chinadress,チーパオ|チャイナドレス,チャイナ服
服装|汉服|漢服,hanfu|漢服
服装|韩服|チマチョゴリ,韓服,hanbok|チマチョゴリ
服装|内衣|下着,ランジェリー,lingerie,underwear,ブラ,インナー,ショーツ,ブラジャー,panty,panties,bra,パンティ,パンティー,アンダーウェア,下着セット,ランジェリーセット|下着,ランジェリー
服装|情趣内衣|ベビードール,ネグリジェ,babydoll,テディ|ベビードール,ネグリジェ
服装|乳贴|ニップレス,ニプレス,nipple covers,nipple pasties|ニップレス
服装|睡衣|パジャマ,pajamas,pajama,ナイトウェア,寝間着,sleepwear,nightwear,night wear|パジャマ
服装|浴巾浴袍|バスタオル,バスローブ,タオル|バスタオル,バスローブ
服装|紧身衣|ボディスーツ,bodysuit,ラバースーツ,ぴっちり,latex,ラテックス,ボディースーツ,rubber,ラバー|ボディスーツ,ラバースーツ
服装|连体紧身衣|レオタード,leotard,ハイレグ|レオタード,ハイレグ
服装|运动服|ジャージ,スポーツウェア,jersey,トラックジャケット,sportswear,トレーニングウェア,ジャージー,ジャージ女子|ジャージ,スポーツウェア
服装|运动内衣|スポブラ,スポーツブラ,sports bra|スポブラ
服装|紧身裤|レギンス,スパッツ,leggings,spats|レギンス,スパッツ
服装|斗篷|マント,ケープ,cape,cloak,ポンチョ,poncho|マント,ケープ,ポンチョ
服装|长袍|ローブ,robe|ローブ
服装|铠甲|アーマー,鎧,armor,甲冑,プロテクター|アーマー,鎧,甲冑
服装|战斗服|戦闘服,バトルスーツ,プラグスーツ|戦闘服,バトルスーツ
服装|军服|軍服,ミリタリージャケット,military uniform|軍服
服装|宇航服|宇宙服,スペーススーツ|宇宙服
服装|白大褂|白衣,lab coat,ドクター|白衣
服装|护士服|ナース服,ナースキャップ|ナース服
服装|修女服|修道服,シスター服|修道服
服装|圣诞服|サンタ服,サンタコス,ミニスカサンタ,クリスマス衣装|サンタ服,サンタコス
服装|偶像服|アイドル衣装,ステージ衣装|アイドル衣装,ステージ衣装
服装|魔女服|魔女服,魔女衣装|魔女服
服装|围裙|エプロン,apron,エプロンドレス|エプロン
服装|袜子|ソックス,靴下,socks,レッグウェア,legwear|ソックス,靴下
服装|过膝袜|ニーハイ,ニーソ,ニーハイソックス,オーバーニー,thigh highs,ニーソックス,thigh high,thighhigh|ニーハイ,ニーソ
服装|泡泡袜|ルーズソックス,loose socks|ルーズソックス
服装|腿套|レッグウォーマー,leg warmers|レッグウォーマー
服装|丝袜|タイツ,ストッキング,tights,stockings,stocking,パンスト|タイツ,ストッキング
服装|网袜|網タイツ,fishnet,網タイ,網ソックス,fishnets,fishnet tights|網タイツ
服装|吊带袜|ガーター,ガーターベルト,garter,ガーターストッキング,garterbelt,garter belt|ガーター
服装|靴子|ブーツ,boots,ロングブーツ,厚底ブーツ,ニーハイブーツ,ショートブーツ|ブーツ
服装|厚底|厚底,厚底ブーツ,厚底スニーカー,platform|厚底
服装|鞋|靴,シューズ,shoes,履物|シューズ
服装|运动鞋|スニーカー,sneakers,ハイカット,sneaker|スニーカー
服装|乐福鞋|ローファー,loafers|ローファー
服装|高跟鞋|ヒール,ハイヒール,パンプス,heels,high heels,highheel,highheels,high heel|ハイヒール,パンプス
服装|凉鞋拖鞋|サンダル,sandals,スリッパ,ビーサン,sandal,slipper,slippers|サンダル,スリッパ
服装|木屐草履|下駄,草履,geta|下駄,草履
服装|手套|手袋,グローブ,glove,gloves,ロンググローブ,オペラグローブ|手袋,グローブ
服装|束腰|コルセット,corset|コルセット
服装|套装|セットアップ,セット,fullset,フルセット,衣装セット,3d衣装セット,セット衣装,フルセット衣装,コーディネートセット,コーデセット,setcloth|セットアップ,フルセット
服装|叠穿|レイヤード,layered,重ね着|レイヤード
服装|蕾丝|レース,lace|レース
服装|荷叶边|フリル,frill,フリフリ,フリルスカート|フリル
服装|透视|シースルー,透け,sheer,メッシュ,シアー,透け感|シースルー
服装|皮革|レザー,leather,エナメル,ボンテージ,革|レザー,エナメル
服装|绑带|拘束,ボンデージ,bondage,ボンデージ衣装|ボンデージ
服装|玩偶装|着ぐるみ,きぐるみ,kigurumi|着ぐるみ
服装|兔女郎装|バニースーツ,バニー服,逆バニー,bunny suit,バニー衣装,bunnysuit,bunny costume|バニースーツ,バニー服,逆バニー
服装|拉链|ジッパー,ファスナー,zipper|
服装|系带|レースアップ,lace-up,lace up|
服装|格纹|チェック,チェック柄,plaid,タータン|チェック柄
服装|花卉图案|花柄,floral print,flower print|
服装|条纹|ボーダー,ストライプ,stripe|ボーダー,ストライプ
服装|波点|ドット,水玉,polka dot|水玉

外观|长发|ロングヘア,ロング,long hair,longhair,スーパーロング,ロングヘアー,long|ロングヘア
外观|短发|ショートヘア,ショート,short hair,shorthair,ショートカット|ショートヘア
外观|中长发|ミディアム,ミディアムヘア,セミロング,medium hair|ミディアム,セミロング
外观|波波头|ボブ,bob,ボブヘア,ショートボブ,bob hair,bobhair,bob cut|ボブ
外观|蘑菇头|マッシュ,マッシュルーム,マッシュヘア|マッシュ
外观|公主切|姫カット,hime cut|姫カット
外观|齐刘海|ぱっつん,ぱっつん前髪|ぱっつん
外观|刘海|前髪,bangs|前髪
外观|中分|センターパート,センター分け|センターパート,センター分け
外观|露额头|おでこ,デコ出し|おでこ
外观|遮眼刘海|目隠れ,片目隠れ|目隠れ
外观|双马尾|ツインテール,ツインテ,twintails,twin tails,twintail,twin tail,twin-tail|ツインテ
外观|低双马尾|ローツイン,おさげ,ローツインテール|ローツイン,おさげ
外观|侧马尾|サイドテール,side tail,サイドポニー|サイドテール,サイドポニー
外观|双丸子|ツーサイドアップ,two side up|ツーサイドアップ
外观|马尾|ポニーテール,ポニテ,ponytail|ポニーテール,ポニテ
外观|丸子头|お団子,おだんご,シニヨン,bun,団子,お団子ヘア|お団子,おだんご,シニヨン
外观|半扎发|ハーフアップ,half up,halfup|ハーフアップ
外观|编发|三つ編み,編み込み,braid,みつあみ,braids,braided hair|三つ編み,編み込み
外观|卷发|ウェーブ,パーマ,カール,ウェーブヘア,wavy,curly,ゆるふわ,wavy hair,wavehair,wave hair|ウェーブ,パーマ
外观|螺旋卷|縦ロール,ドリル,ドリルヘア|縦ロール,ドリル
外观|直发|ストレート,ストレートヘア,straight|ストレートヘア
外观|外翘|外ハネ|外ハネ
外观|狼尾|ウルフ,ウルフカット,wolf cut,ウルフヘア|ウルフカット
外观|乱发|ぼさぼさ,無造作|ぼさぼさ
外观|男士发型|メンズヘア,オールバック,刈り上げ|メンズヘア,オールバック
外观|呆毛|アホ毛,ahoge|アホ毛
外观|挑染|インナーカラー,メッシュヘア,ツートン,バイカラー|インナーカラー
外观|渐变发|グラデーション,グラデ,グラデーションヘア|グラデ
外观|兽耳|ケモミミ,けも耳,獣耳,animal ears,耳,ear|ケモミミ,けも耳,獣耳
外观|猫耳|猫耳,ねこみみ,cat ears,ネコ耳|猫耳,ねこみみ
外观|兔耳|うさみみ,うさ耳,兔耳,bunny ears,ウサミミ|うさみみ,うさ耳
外观|狐耳|狐耳,きつね耳,fox ears|狐耳
外观|狼耳|狼耳,オオカミ耳,wolf ears|狼耳
外观|犬耳|犬耳,いぬ耳,dog ears|犬耳
外观|熊耳|くま耳,熊耳,bear ears|くま耳
外观|羊角|羊角,ひつじ,羊|羊角
外观|尾巴|しっぽ,尻尾,tail,テール,尾,tails|しっぽ,尻尾
外观|九尾|九尾,九尾狐,nine tails|
外观|角|角,ツノ,horn,horns,鬼|ツノ
外观|翅膀|翼,羽,ウィング,wings,羽根,wing|ウィング
外观|恶魔翅膀|悪魔の羽,悪魔羽,コウモリ羽,蝙蝠,コウモリ翼|悪魔の羽
外观|天使翅膀|天使の羽,天使羽|天使の羽
外观|精灵耳|エルフ耳,エルフ,elf|エルフ
外观|龙|ドラゴン,竜,龍,dragon|ドラゴン
外观|人外|人外,モンスター,monster,非人間|人外
外观|机器人|ロボット,アンドロイド,android,機械化,サイボーグ|アンドロイド,サイボーグ
外观|球体关节|球体関節,ドール,doll|球体関節
外观|异色瞳|オッドアイ,heterochromia|オッドアイ
外观|垂眼|タレ目,たれ目|タレ目
外观|吊眼|ツリ目,つり目|ツリ目
外观|半睁眼|ジト目,半目|ジト目
外观|泪痣|泣きぼくろ,ほくろ|泣きぼくろ
外观|卧蚕|涙袋|涙袋
外观|虎牙|八重歯,牙,キバ|八重歯
外观|鲨鱼齿|ギザ歯,ギザっ歯,サメ歯|ギザ歯
外观|吐舌|舌,舌出し,ベロ|舌出し
外观|舌头|tongue,舌テクスチャ,tongue texture|舌テクスチャ
外观|妆容|メイク,化粧,makeup,アイシャドウ,チーク,make-up|フェイスメイク,アイメイク
外观|乳头|乳首,nipple,nipples|
外观|纹身|タトゥー,tattoo,刺青,入れ墨,ボディペイント,tattoo texture,tatto,tattooed|タトゥー,入れ墨
外观|雀斑|そばかす|そばかす
外观|伤痕|傷,傷跡,scar|傷跡
外观|深色肤|褐色,褐色肌,日焼け,ダークスキン|褐色,日焼け
外观|白皙|色白,白肌|色白
外观|肉垫|肉球,paw pads|肉球
外观|脚|足,feet,foot,素足|素足
外观|毛茸茸|ファー,もふもふ,ケモ毛,fur|もふもふ
外观|胡子|髭,ヒゲ,beard|ヒゲ
外观|触手|触手,tentacle|触手
外观|鳞片|鱗,scales|

颜色|白|白,ホワイト,white,白色|
颜色|黑|黒,ブラック,black,黑色|
颜色|粉|ピンク,pink,粉色|
颜色|红|赤,レッド,red,红色|
颜色|紫|紫,パープル,purple,紫色,ラベンダー|
颜色|浅蓝|水色,ライトブルー,light blue,sky blue,スカイブルー|
颜色|蓝|青,ブルー,blue,蓝色|
颜色|绿|緑,グリーン,green,绿色,ミント|
颜色|灰|グレー,グレイ,gray,grey,灰色|
颜色|棕|茶,茶色,ブラウン,brown|
颜色|米色|ベージュ,beige,クリーム,アイボリー|
颜色|黄|黄,黄色,イエロー,yellow|
颜色|银|銀,シルバー,silver|
颜色|金|金,ゴールド,gold|
颜色|橙|オレンジ,orange|
颜色|藏青|紺,ネイビー,navy|
颜色|酒红|ワインレッド,ボルドー,burgundy|
颜色|粉彩|パステル,pastel,パステルカラー|
颜色|霓虹|ネオン,neon,蛍光色|
颜色|黑白|モノクロ,モノトーン,monotone,白黒|
颜色|彩虹|レインボー,虹色,rainbow,オーロラ|
颜色|透明|クリア,透明,clear,transparent|

饰品|蝴蝶结|リボン,ribbon,ボウ|リボン
饰品|项圈 Choker|チョーカー,choker,首輪,collar|チョーカー,首輪
饰品|项链|ネックレス,necklace,ペンダント,pendant|ネックレス,ペンダント
饰品|耳环|イヤリング,earrings,イヤーカフ,ear cuff,耳飾り,earring|イヤリング,イヤーカフ
饰品|穿孔|ピアス,piercing,へそピ,ボディピアス,舌ピ,pierce|ピアス
饰品|戒指|指輪,リング,ring|指輪
饰品|手镯|ブレスレット,バングル,bracelet,リストバンド|ブレスレット,バングル
饰品|脚链|アンクレット,anklet|アンクレット
饰品|手表|腕時計,ウォッチ,懐中時計,時計,wristwatch|腕時計,懐中時計
饰品|胸针|ブローチ,brooch,バッジ,缶バッジ|ブローチ,缶バッジ
饰品|宝石|宝石,ジュエリー,jewel,クリスタル,crystal|宝石,クリスタル
饰品|珍珠|パール,pearl,真珠|パール
饰品|帽子|帽子,ハット,hat|帽子,ハット
饰品|棒球帽|キャップ,cap,ベースボールキャップ|キャップ
饰品|贝雷帽|ベレー帽,ベレー,beret|ベレー帽
饰品|针织帽|ニット帽,ビーニー,beanie|ニット帽,ビーニー
饰品|渔夫帽|バケットハット,バケハ|バケットハット,バケハ
饰品|魔女帽|魔女帽子,とんがり帽子,witch hat|魔女帽子,とんがり帽子
饰品|草帽|麦わら帽子,ストローハット|麦わら帽子
饰品|礼帽|シルクハット,ミニハット,top hat|シルクハット,ミニハット
饰品|军帽|軍帽,制帽|軍帽
饰品|发饰|髪飾り,ヘアアクセ,ヘアアクセサリー,hair ornament,hairaccessory|髪飾り,ヘアアクセ
饰品|发夹|ヘアピン,ヘアクリップ,hairpin,バレッタ|ヘアピン,ヘアクリップ
饰品|发箍|カチューシャ,ヘアバンド,ヘッドバンド,hairband,hair band|カチューシャ,ヘアバンド
饰品|头饰|ヘッドドレス,headdress,ブリム,頭飾り|ヘッドドレス
饰品|发簪|簪,かんざし,kanzashi|かんざし
饰品|发圈|シュシュ,ヘアゴム,scrunchie|シュシュ
饰品|头纱|ベール,ヴェール,veil|ベール,ヴェール
饰品|皇冠|王冠,ティアラ,crown,tiara,クラウン|王冠,ティアラ
饰品|花冠|花冠,フラワークラウン|花冠
饰品|眼镜|眼鏡,メガネ,めがね,glasses,丸眼鏡|眼鏡,メガネ
饰品|墨镜|サングラス,sunglasses,グラサン|サングラス
饰品|护目镜|ゴーグル,goggles,バイザー,visor|ゴーグル,バイザー
饰品|眼罩|眼帯,アイマスク,目隠し,eyepatch|眼帯,アイマスク,目隠し
饰品|口罩|マスク,mask,口マスク|マスク
饰品|面具|仮面,お面,狐面,ペストマスク|仮面,お面,狐面
饰品|防毒面具|ガスマスク,gas mask|ガスマスク
饰品|头盔|ヘルメット,helmet|ヘルメット
饰品|耳机|ヘッドホン,ヘッドフォン,headphones,イヤホン,headphone|ヘッドホン,ヘッドフォン
饰品|耳麦|ヘッドセット,インカム,headset|ヘッドセット,インカム
饰品|包|バッグ,bag,ポーチ,ショルダーバッグ,ハンドバッグ,pouch,かばん,鞄|バッグ,ポーチ
饰品|背包|リュック,バックパック,backpack,ランドセル|リュック,ランドセル
饰品|武器|武器,weapon|武器
饰品|剑|剣,sword,大剣,ソード|大剣
饰品|刀|刀,日本刀,katana,太刀|日本刀
饰品|枪|銃,gun,ライフル,ハンドガン,ピストル,rifle|ライフル,ハンドガン
饰品|镰刀|鎌,大鎌,scythe|大鎌
饰品|法杖|杖,ステッキ,staff,ワンド,wand|ステッキ,ワンド
饰品|盾|盾,シールド,shield|
饰品|弓|弓,弓矢|弓矢
饰品|小刀|ナイフ,knife,短剣|ナイフ,短剣
饰品|光环|ヘイロー,ヘイロウ,天使の輪,halo,光輪,ヘイローリング|ヘイロー,天使の輪
饰品|锁链|チェーン,鎖,chain,chains|チェーン
饰品|手铐|手錠,手枷,足枷,handcuffs|手錠
饰品|腰带|ベルト,belt|ベルト
饰品|束带|ハーネス,harness,レッグベルト,太ももベルト,ハーネスベルト|ハーネス,レッグベルト
饰品|绷带|包帯,絆創膏,ばんそうこう,bandage|包帯,絆創膏
饰品|美甲|ネイル,nail,ネイルチップ,つけ爪,爪,ジェルネイル,ネイルテクスチャ|ネイル
饰品|花饰|花,フラワー,flower,花飾り|フラワー,花飾り
饰品|玫瑰|薔薇,バラ,rose,ローズ|薔薇
饰品|羽毛|羽根飾り,フェザー,feather|フェザー
饰品|玩偶|ぬいぐるみ,plushie,人形|ぬいぐるみ
饰品|十字架|十字架,クロス,cross,ロザリオ|十字架,ロザリオ
饰品|爱心|ハート,heart,ハートモチーフ|
饰品|星星|星モチーフ,スター,star|
饰品|月亮|月,ムーン,moon,三日月|三日月
饰品|蝴蝶|蝶,バタフライ,butterfly,蝶々|
饰品|领带|ネクタイ,necktie,tie|ネクタイ
饰品|领结|蝶ネクタイ,ボウタイ,リボンタイ,bow tie|蝶ネクタイ,ボウタイ
饰品|铃铛|鈴,ベル,bell|
饰品|围巾|マフラー,スカーフ,scarf,ストール|マフラー,スカーフ
饰品|耳罩|イヤーマフ,耳あて|イヤーマフ
饰品|袖套|アームカバー,アームウォーマー,arm cover|アームカバー,アームウォーマー
饰品|吊带|サスペンダー,suspenders|サスペンダー
饰品|腿环|ガーターリング,太ももリング|ガーターリング
饰品|流苏|タッセル,tassel,房|タッセル
饰品|毛球|ポンポン,pom pom|ポンポン
饰品|铆钉|スタッズ,studs,鋲|スタッズ
饰品|钥匙扣|キーホルダー,チャーム,charm|キーホルダー,チャーム
饰品|伞|傘,和傘,日傘,umbrella,parasol|和傘,日傘
饰品|扇子|扇子,扇,団扇,fan|扇子
饰品|灯笼|提灯,ランタン,lantern|提灯,ランタン
饰品|护符|お札,御札,お守り,talisman|お札,お守り
饰品|烟|タバコ,煙草,キセル,cigarette|タバコ,煙草,キセル
饰品|食物饮料|食べ物,フード,food,ドリンク,飲み物,drink|
饰品|乐器|楽器,ギター,guitar,マイク,microphone|楽器,ギター
饰品|手机相机|スマホ,スマートフォン,カメラ,camera|スマホ,カメラ
饰品|书|本,book,魔導書|魔導書
饰品|宠物|ペット,pet,使い魔|使い魔
饰品|机械部件|メカパーツ,機械パーツ,サブアーム,mecha parts|メカパーツ,サブアーム
饰品|义肢|義手,義足,prosthetic|義手,義足
饰品|载具|乗り物,車,バイク,vehicle,自転車|バイク
饰品|无人机|ドローン,drone|ドローン
饰品|游泳圈|浮き輪,swim ring|浮き輪
饰品|家具|家具,ソファ,椅子,テーブル,ベッド,furniture,sofa,chair,机|ソファ
饰品|室内摆件|インテリア,観葉植物,クッション,ラグ,本棚,照明|インテリア
饰品|道具|プロップ,prop,props,持ち物,ハンドアイテム,小道具,3d props,3d prop|プロップ

功能|lilToon|liltoon,lil toon,liltoon対応,liltoon shader|liltoon
功能|Poiyomi|poiyomi,poiyomi対応|poiyomi
功能|Modular Avatar|modularavatar,modular avatar,ma対応,modular avatar対応,ma,モジュラーアバター,modular,modularavatar設定済み,modular avatar設定済み|modular avatar,modularavatar
功能|MA 一键穿|ma導入,ワンクリック導入,かんたん導入,簡単導入,easywear|ワンクリック導入
功能|PhysBone|physbone,physbones,physbone対応,揺れもの,pb|physbone
功能|物理摇晃|揺れ,揺れ物,ゆれもの,スカート揺れ|揺れもの,揺れ物
功能|穿模防止|貫通防止,貫通対策|貫通防止,貫通対策
功能|接触检测|contact,contacts,vrc contact,vrc contacts,接触判定,コンタクトギミック|
功能|表情|表情,表情アニメーション,表情改変,expression,表情差分,表情パック,表情セット,表情パッケージ,表情差分あり,facial expression,faceanimation,expressions|表情アニメーション
功能|手势|ハンドサイン,ジェスチャー,gesture|ハンドサイン
功能|口型同步|リップシンク,lipsync,lip sync,口パク|リップシンク
功能|开关切换|オンオフ,on/off,オブジェクトトグル,トグル,toggle,切り替え|オンオフ,on/off
功能|换色|色替え,色変え,カラバリ,カラーバリエーション,色違い|色替え,色変え,カラバリ
功能|形态键|シェイプキー,shapekey,shape key,ブレンドシェイプ,blendshape,blendshapes,faceblendshape,face blendshape,face blendshapes|シェイプキー,shapekey
功能|体型调整|体型変更,胸サイズ,バストサイズ,体型調整|体型変更,胸サイズ,バストサイズ
功能|全身追踪|fbt,フルトラ,フルトラッキング|フルトラ
功能|面部追踪|フェイストラッキング,face tracking,facialtracking,facial tracking,パーフェクトシンク,perfect sync,facetracking,vrcft,pico4pro,questpro,liptracking,lip tracking,pico 4 pro,quest pro|フェイストラッキング,パーフェクトシンク
功能|眼动追踪|アイトラッキング,eye tracking,eyetracking,viveproeye|アイトラッキング
功能|眨眼|まばたき,まばたきアニメーション,blink,blinking|まばたきアニメーション
功能|粒子特效|パーティクル,particle,エフェクト,effect,vfx,particlesystem,パーティクル付き,粒子|パーティクル
功能|发光|発光,光る,エミッション,emission,ライト,light|発光,エミッション
功能|动作 Emote|エモート,emote,ダンス,dance|エモート
功能|姿势|ポーズ,pose,ポーズ集,ポーズ素材,pose set,pose集|ポーズ
功能|AFK|afk,afkモーション,afk motion|afk
功能|移动动作|ロコモーション,locomotion|ロコモーション
功能|AudioLink|audiolink|audiolink
功能|着色器|シェーダー,shader|シェーダー
功能|贴图|テクスチャ差分,改変用テクスチャ,マットキャップ,matcap|マットキャップ
功能|世界道具|udon,ワールドギミック,udonsharp,udonギミック,vrchatワールドギミック|udon
功能|Mochi Fitter|もちふぃった～,もちふぃった〜,もちふぃったー,もちふぃった,mochifitter,mochi fitter|もちふぃった,mochifitter
功能|NDMF|ndmf,ndm framework,non-destructive modular framework|
功能|VRCFury|vrcfury,vrc fury|vrcfury
功能|BlendShare|blendshare,blend share|blendshare
功能|Unity 编辑器扩展|エディタ拡張,エディター拡張,editor拡張,unityeditor拡張,unity editor拡張,unity editor extension|エディタ拡張,エディター拡張
功能|可拿取|ピックアップ,pickup,持てる|
功能|通用|汎用,汎用型,generic|
功能|同步|同期,sync,synced|
功能|轻量|軽量,軽量化,低ポリ|軽量
功能|含 PSD|psd,psd同梱,psd付き|psd
功能|含 FBX|fbx,fbx同梱,fbx形式,fbxモデル,fbxオブジェクト|fbx同梱
功能|含 Prefab|prefab,prefab付き,prefab同梱,プレハブ,プレファブ,unity prefab|
功能|免费|無料,free,0円,フリー,無料dl,free dl,期間限定無料|
功能|商用可|商用利用可,商用可|商用利用可,商用可
功能|可改造|改変可,改変可能|

体型|标准|標準体型,普通体型|
体型|Q版|ちびキャラ,ちび,デフォルメ,chibi,sd,ミニキャラ,ちびアバター|デフォルメ,ちびキャラ
体型|小只|ロリ,小柄,低身長,petite,ちっちゃい|小柄
体型|高挑|高身長,長身,tall|高身長
体型|丰满|巨乳,爆乳,むちむち,ムチムチ,グラマー,ぽっちゃり,thicc|むちむち
体型|贫乳|貧乳,ちっぱい|貧乳,ちっぱい
体型|肌肉|筋肉,マッチョ,muscular,筋肉質|筋肉
体型|正太|ショタ,shota,少年|ショタ

平台|Quest 对应|quest,quest対応,android,android対応,クエスト対応|quest対応,quest 対応,android対応
平台|PC 专用|pc専用,pc only,pc版|pc専用
平台|VRChat SDK3|sdk3,sdk3.0,vrcsdk3,vrc sdk3,vrchat sdk3,av3|
平台|VCC|vcc,vrchat creator companion|
平台|MMD|mmd,mmd対応,mikumikudance,pmx,pmxモデル|mmd
平台|VRM|vrm,vrm対応,vrm1.0|vrm
平台|VRoid|vroid,vroid studio|vroid
平台|cluster|cluster,cluster対応|cluster
平台|Resonite|resonite,neosvr,neos|resonite
平台|ChilloutVR|chilloutvr,cvr|chilloutvr
平台|VTuber|vtuber,vtube,vseeface,warudo,配信,vruber|vtuber
平台|Blender|blender対応,blendファイル|

季节|春天|春,spring,春服,桜,さくら|
季节|夏天|夏,サマー,summer,夏服,summer outfit,summer wear,夏コーデ,夏の装い,夏らしい,暑い夏|
季节|秋天|秋,autumn,fall,秋服|
季节|冬天|冬,ウィンター,winter,冬服,winter outfit|
季节|圣诞|クリスマス,christmas,xmas,サンタ,santa,クリスマス衣装|クリスマス
季节|万圣节|ハロウィン,halloween,ハロウィーン,ハロウィン衣装,halloween costume|ハロウィン
季节|情人节|バレンタイン,valentine,ホワイトデー,バレンタインデー|バレンタイン
季节|新年|正月,お正月,新年,年賀|お正月
季节|夏日祭|夏祭り,お祭り,縁日|夏祭り
季节|旧历新年|春節,旧正月|春節

主题|婚礼|ウェディング,wedding,花嫁,ブライダル|ウェディング,花嫁
主题|海边|海,ビーチ,beach,マリン,marine,sea|マリン
主题|泳池|プール,pool|
主题|度假|リゾート,resort,トロピカル,tropical|リゾート
主题|温泉|温泉,onsen,銭湯|温泉
主题|甜点|スイーツ,sweets,お菓子,ケーキ|スイーツ
主题|咖啡馆|カフェ,cafe,喫茶|
主题|星空|星,星空,space,星座,夜空|星空
主题|宇宙|宇宙,惑星,銀河,galaxy|銀河
主题|夜景|夜景,night,都会|夜景
主题|魔法|魔法,magic,魔術,魔導,魔法使い|魔法
主题|童话|メルヘン,おとぎ話,童話,fairytale|メルヘン
主题|中世纪|中世,中世ヨーロッパ,medieval|中世
主题|游戏|ゲーム,game,ゲーマー,gaming|
主题|电竞|eスポーツ,esports|
主题|舞台演出|ライブ,ステージ,live,イベント|
主题|音乐|音楽,music|
主题|摄影|撮影,写真,photography,photo shoot|
主题|俱乐部|クラブ,club,dj|
主题|动物|動物,animal,アニマル|アニマル
主题|猫|ねこ,cat,黒猫,子猫,neko,kitty|黒猫
主题|兔|うさぎ,rabbit,ウサギ,兎,兔,usagi|
主题|狐|きつね,fox,キツネ,狐|
主题|狗|いぬ,dog,わんこ,犬|わんこ
主题|熊|くま,bear,クマ|
主题|狼|狼,オオカミ,wolf|
主题|牛|牛,ウシ,cow|
主题|鸟|鳥,bird,ペンギン|
主题|海洋生物|サメ,鮫,shark,人魚,マーメイド,mermaid,魚,クラゲ,jellyfish,深海|人魚,マーメイド
主题|水|水,water,水中|
主题|雨|雨,雨の日,梅雨,rain,rainy|
主题|雪|雪,snow|
主题|云|雲,cloud,clouds|
主题|泡泡|シャボン玉,bubble,泡|シャボン玉
主题|植物|植物,plant,葉っぱ,草|
主题|幽灵|おばけ,幽霊,ゴースト,ghost|
主题|房间|部屋,ルーム,room|
主题|住宅|家,住宅,住居|
主题|卧室|寝室,ベッドルーム,bedroom|ベッドルーム
主题|客厅|リビング,living|リビング
主题|厨房|キッチン,kitchen|キッチン
主题|学校场景|教室,学校ワールド|教室
主题|战争|戦争,war,兵士,soldier|
`

type canonTag struct {
	Key     string // 分组/中文名
	Group   string
	Name    string
	tags    map[string]bool // 折叠后的 BOOTH 标签写法
	keyword []string        // 折叠后的关键词
}

var canonTags = parseTagDict(tagDictText)

// rawToCanon：折叠后的 BOOTH 标签写法 → 规范标签（一个写法可以属于多个，如「宇宙」既是科幻也是星空）。
var rawToCanon = func() map[string][]*canonTag {
	m := map[string][]*canonTag{}
	for _, c := range canonTags {
		for raw := range c.tags {
			m[raw] = append(m[raw], c)
		}
	}
	return m
}()

func parseTagDict(text string) []*canonTag {
	var out []*canonTag
	for _, line := range strings.Split(text, "\n") {
		parts := strings.Split(strings.TrimSpace(line), "|")
		if len(parts) < 3 || parts[0] == "" {
			continue
		}
		c := &canonTag{Group: parts[0], Name: parts[1], Key: parts[0] + "/" + parts[1], tags: map[string]bool{}}
		for _, t := range strings.Split(parts[2], ",") {
			if t = foldText(t); t != "" {
				c.tags[t] = true
			}
		}
		if len(parts) > 3 {
			for _, k := range strings.Split(parts[3], ",") {
				if k = foldText(k); k != "" {
					c.keyword = append(c.keyword, k)
				}
			}
		}
		out = append(out, c)
	}
	return out
}

// 不当标签用的原始标签：店铺别称和太泛的词，只影响规范标签浏览。
var junkTags = func() map[string]bool {
	m := map[string]bool{}
	for _, t := range strings.Split("ゼーレ,beck,beckenziwear,addre,あどれ,あどれ服,ひゅうがなつ,"+
		"衣類,服装,衣服,洋服,vrchat服,3dキャラクター服,3dモデル服,単品衣装,着替え,アバターアイテム,アバターアクセサリー,vrcアクセサリー,3d character attachment,3d character attachments,vrchat想定モデル(アクセサリー),3dモデル 小物,3d装飾品,3dキャラクター装飾,3davatar,3d의류,3d모델링,小物3d,アセット,キャラクター,装飾,いしょー,アクセ,衣装小物,オリジナルモデル,"+
		"ピンク♡プリン,pink♡pudding,addrecollection,add+re:collection,アドコレ,アドレコレクション,ブイアールチャット,vrchat用アクセサリ,vrchat用アクセサリー,vrchat限定モデル(アクセサリー),3d衣類,お洋服,"+
		"ぶいちゃ,vrc想定アクセサリー,3dキャラクター用衣装,セール中,メディア掲載ok,メディア掲載okショップ,高品質,3dアイテム,vrc 衣装,着せ替え,3dclothing,costume,set,3d clothes,accesories,accessories,vrc model,オリジナル3dアバター,装飾品,新着,3d models,3d用オブジェクト,sale品,3dモデル小物,vrchat3d,vrアバター,vrチャット,vrc asset,ゲーム素材,3dアバター,衣装デザイン,3d modeling,3dcloth,3dclothes,3dモデリング,unityeditor,アバター用小物,3d衣装バーチャルファッション,fashion,top,tops,プリセット,おしゃれ,綺麗,女性向け,ツール,tool,humanoid,efbody,novabody,bodyset2,アバター改変,コーディネート,vrc想定モデル,vrchat想定モデル,vrchat可,vrchat利用可,vrchat用,vrchat衣装,vrc衣装,vrchat想定,vrc想定,vrc対応,vrchatアバター,vrchat model,vrchat avatar,vrchat 3dモデル,vrchatアクセサリー,vrchat想定アクセサリー,3dモデル衣装,3d衣装モデル,3d衣装・装飾品,3dキャラクター用装飾,3d clothing,3dデータ,3d素材,3dcg素材,アバター服,アバター衣装,アクセサリ,cloth,vr,unitypackage,unity3d,avatar3.0,sale,セール,新作,new,high quality,専用,改変,コーデ,mio3io,"+"vrchat,vrc,vrchat想定,vrchat向け,3d,3dモデル,3d衣装,3d小物,3dアクセサリー,3dキャラクター,3dcg,unity,アバター,avatar,衣装,衣装モデル,対応,blender,booth,オリジナル,オリジナル3dモデル,モデル,model,小物,アクセサリー,accessory,ファッション,服,outfit,clothes,テクスチャ,texture,素材,無料配布", ",") {
		m[foldText(t)] = true
	}
	return m
}()

const otherTagMin = 3 // 「其他」里只列本地至少这么多素材在用的原始标签

type tagStat struct {
	Key     string   `json:"key"`
	Name    string   `json:"name"`
	Count   int      `json:"count"`
	Raw     []string `json:"raw,omitempty"` // 对应到的原始标签（最多 8 个，悬停提示用）
	CoverID string   `json:"coverId,omitempty"`
	Cover   string   `json:"cover,omitempty"`
	Hint    string   `json:"hint,omitempty"` // 「多为 衣服 120 · 常配 Manuka 40」
}

type tagGroupStat struct {
	Name string    `json:"name"`
	Tags []tagStat `json:"tags"`
}

// canonIndex：规范标签 → 素材 ID；buildTagIndex 里一起算。
type canonIndex struct {
	mu     sync.RWMutex
	items  map[string][]string        // 规范标签 Key（含「其他/原始标签」）→ 素材 ID
	raw    map[string]map[string]bool // 规范标签 Key → 用到的原始标签
	groups []tagGroupStat
}

// itemCanonTags：一个素材的规范标签 Key。avatarWords 是模型名和别名（折叠后），这些不进「其他」。
func itemCanonTags(item *Item, info *boothInfo, avatarWords map[string]bool, rawOut map[string]map[string]bool) (keys []string, others []string) {
	seen := map[string]bool{}
	add := func(c *canonTag, raw string) {
		if !seen[c.Key] {
			seen[c.Key] = true
			keys = append(keys, c.Key)
		}
		if raw != "" && rawOut != nil {
			if rawOut[c.Key] == nil {
				rawOut[c.Key] = map[string]bool{}
			}
			rawOut[c.Key][raw] = true
		}
	}
	if info != nil {
		for _, t := range info.Tags {
			f := foldText(t)
			if f == "" {
				continue
			}
			if cs := rawToCanon[f]; len(cs) > 0 {
				for _, c := range cs {
					add(c, t)
				}
				continue
			}
			if !junkTags[f] && !isAvatarTag(f, avatarWords) && !isHangul(f) && !isDigits(f) && !strings.HasSuffix(f, "対応") && len([]rune(f)) <= 24 {
				others = append(others, t)
			}
		}
	}
	title := foldText(item.Title)
	if info != nil {
		title += " " + foldText(info.Name)
	}
	var desc string
	for _, c := range canonTags {
		if seen[c.Key] || len(c.keyword) == 0 {
			continue
		}
		text := title
		if c.Group == "功能" && info != nil {
			if desc == "" {
				desc = foldText(info.Desc)
			}
			text += " " + desc
		}
		for _, k := range c.keyword {
			if strings.Contains(text, k) {
				add(c, "")
				break
			}
		}
	}
	return keys, others
}

// 常见模型名（内置别名之外的），只用来把「〇〇用」这类适配标签挡在「其他」外面，不参与模型识别。
var extraAvatarWords = strings.Split("レピ,lepi,幽狐族のお姉様,透羽,黑见,龍のヨルちゃん,ミレド,miredo,muromu,yugimiyo,yugi,ティコ,tycho,レイニィ,ユーフォリカ,リミリア,limilia,白雨,hakuu,lasyusya,lunary,エミスティア,emistia,ミーシェ,リーサルフリート,ぽんでろ,ポンデロニウム,りこりす,licolis,lowtus,necomaid,utona,haolan,キュリシア,curishia,platinum,キシャ,kirsch,デルタフレア,deltaflair,ノクア,nokua,邪竜メルヴィ,量産型のらきゃっと,量産型のらきゃっとぷらす,瑞希mizuki,"+
	"ソルト,salt,ちゆ,chiyu,haruka,mariel,マリエル,京狐,lise,nenmir,yena,ふぁふぁ,faafaa,"+
	"萌,moe,エク,eku,イチゴ,いちご,ichigo,プラム,plum,まめふれんず,mamefriends,彼方,ネメシス,nemesis,フィユエ,fyuett,シアン,ミルク,凪,しお,sio,ルーナリット,こまど,komado,墨惺,+head,plushead,アルエ,alue,alué,エルシオン,ウルキ,りる,しゅあん,shuan,あまなつ,クマリ,ひきくまりのクマリ,kumaly,kumari,まるぼでぃ,marubody,リンネ,linne,nakiya,ちと,mumus,アッシュ,泣夜,ikusia,elusion,こうめ,しんら,りあ,ルキフェル,むろむ,アズキ,みつまめ,とと,ぷらすわん,みさき,ウズルハ,セレナ,リアアリス,みみのこ,ろう,クロンカ,珀杏,kisha,はるか,ソフィナ,ラズリ,ルチカ,ひかるん,ぽわり,コロネ,セフィラ,sephira,lumina,ルミナ,miltina,selesta,hanka,斑霞,うらら,しょこら,みずき,かぷちや,ラスク,mio,カリン,karin,ルーシュカ,ライム,lime,シフォン,chiffon,ミルフィ,milfy,桔梗,kikyou,kikyo,mayo,まよ,舞夜,maya,ルルネ,rurune,ラムネ,ramune,森羅,shinra,しなの,shinano,マヌカ,manuka,愛莉,airi,セレスティア,selestia,ミルティナ,milltina,ショコラ,chocolat,瑞希,mizuki,リーファ,leefa,イメリス,imeris,狛乃,komano,chocolate,あのめあ,うささき,デルタフレア,selena,sinano,イルネル,リルレオ,ロンファ,まお,キシャ,クララ,ネミア,リセ,ルゼブル,lzebul,愛梨,紗夜,suzuya,みなせ,シウシウ,ナナセ・ノワール,ナナセ,nanase noir,ミリアム,miriam,悠莉,こまの,komane,ましゅめろ,ウルタラ,リュミィ,baku,獏,celestia,yuri,まりえる,イサナイ,イサナイ・ヌク,サラ,ゾメ,ノラフィリカ,ハオラン,ミルクre,メルヴィ,黒見,anomea,みなほし,ナユ,ルーニャ,luchika,lucifer,うるる,もえ,ウェンディ,wendy,コマネ,サバラム,フィリナ,プラチナ,ash,lazuli,rindou,velle,ししゅか,まふゆ,りりえ,オルトア,ファジー,マロン,ミヨ,ユギ,ユギミヨ,イオ,イオ・ドラゴニュート,ウトナ,セイラン,ミシェラ,ルナト,ルフィナ,kalne,イェーナ,イヨ,エルキュナ,エルキュナ2,ピューマのぷまちゃん,ぷま,リコリネ,ルシナ,ルナリィ,累惟,euphorika,hakua,lasyusha,lashusha,lunalitt,uruki,かなた,みなみ,むんき,ももね,ノラミアリィ,リナ,杏里,hikarun,menno,rui,azuki,rio,くりねこ,すずはな,はんか,ぼくせい,まや,サリア,ネージュ,rize,powari,manuka,moe,milk,nemu,eden,dps,9b3d,黒见", ",")

// 去掉这些后缀后是模型名的，就是适配标签（已折叠：平假名当片假名）
var avatarSuffixes = func() []string {
	var out []string
	for _, s := range []string{"ちゃん専用", "専用", "專用", "专用", "適配", "适配", "向け", "対応", "想定", "アバター", "衣装", "texture", "テクスチャ", "eyes", "eye", "face", "ちゃん", "さん", "くん", "用", "3d", "素体"} {
		out = append(out, foldText(s))
	}
	return out
}()

// isAvatarTag：f（折叠后）是不是某个模型名的写法：去掉「用」「専用」「ちゃん」「3D」等后缀，或按空格、括号拆开后有一段是模型名。
func isAvatarTag(f string, avatarWords map[string]bool) bool {
	parts := append([]string{f}, strings.FieldsFunc(f, func(r rune) bool {
		return strings.ContainsRune(" -_()（）{}[]【】/・|,、~～", r)
	})...)
	for _, p := range parts {
		for i := 0; i < 5 && p != ""; i++ {
			if avatarWords[p] {
				return true
			}
			cut := false
			for _, suf := range avatarSuffixes {
				if strings.HasSuffix(p, suf) && len(p) > len(suf) {
					p = strings.TrimSpace(strings.TrimSuffix(p, suf))
					cut = true
					break
				}
			}
			if !cut {
				break
			}
		}
		if avatarWords[p] {
			return true
		}
	}
	return false
}

// isDigits：全是数字（多半是 Booth 商品号）
func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// isHangul：全是韩文（BOOTH 上的韩文标签几乎都是模型名的韩文写法）
func isHangul(s string) bool {
	n := 0
	for _, r := range s {
		if r == ' ' {
			continue
		}
		if r < 0xAC00 || r > 0xD7A3 {
			return false
		}
		n++
	}
	return n > 0
}

// summarize：按分组整理，每组按数量从多到少；「其他」放最后。调用方持有 lib 读锁（读封面）。
func summarizeCanon(items map[string][]string, raw map[string]map[string]bool, byID map[string]*Item) []tagGroupStat {
	groups := map[string][]tagStat{}
	for key, ids := range items {
		group, name, _ := strings.Cut(key, "/")
		s := tagStat{Key: key, Name: name, Count: len(ids)}
		if group == "其他" && s.Count < otherTagMin {
			continue
		}
		for _, id := range ids {
			if it := byID[id]; it != nil && it.Cover != "" {
				s.CoverID, s.Cover = id, it.Cover
				break
			}
		}
		for r := range raw[key] {
			s.Raw = append(s.Raw, r)
		}
		sort.Strings(s.Raw)
		if len(s.Raw) > 8 {
			s.Raw = s.Raw[:8]
		}
		groups[group] = append(groups[group], s)
	}
	var out []tagGroupStat
	for _, g := range append(append([]string{}, tagGroupOrder...), "其他") {
		tags := groups[g]
		if len(tags) == 0 {
			continue
		}
		sort.Slice(tags, func(i, j int) bool {
			if tags[i].Count != tags[j].Count {
				return tags[i].Count > tags[j].Count
			}
			return tags[i].Name < tags[j].Name
		})
		if g == "其他" && len(tags) > 300 {
			tags = tags[:300]
		}
		out = append(out, tagGroupStat{Name: g, Tags: tags})
	}
	return out
}
