// Gera e lê save.bin, a amostra de pkg/save/nrbf_test.go. Com esta pasta copiada
// para fora do repositório e montada em /src:
//
//   docker run --rm -v "$PWD:/src" -w /src mcr.microsoft.com/dotnet/sdk:8.0 dotnet run -- write save.bin
//   docker run --rm -v "$PWD:/src" -w /src mcr.microsoft.com/dotnet/sdk:8.0 dotnet run -- read save.bin
//
// Só abra arquivos seus: o BinaryFormatter executa o que o arquivo mandar.
using System.Globalization;
using System.Runtime.Serialization.Formatters.Binary;

CultureInfo.CurrentCulture = CultureInfo.InvariantCulture;
if (args[0] == "write")
{
    using var output = File.Create(args[1]);
    new BinaryFormatter().Serialize(output, Sample.Create());
    return;
}
using var input = File.OpenRead(args[1]);
((GameSave)new BinaryFormatter().Deserialize(input)).Print();

enum Difficulty { Easy, Normal, Hard }

[Serializable]
class Entity
{
    private int _hp = 100;
    public string Name { get; set; } = "";
    public int Hp { get => _hp; set => _hp = value; }
}

[Serializable]
struct Position
{
    public float X, Y;
}

[Serializable]
class Item
{
    public string Id = "";
    public int Count;
}

[Serializable]
class Player : Entity
{
    public Position Position;
    public Item? Weapon;
    public Item? Shield;
    public Player? Rival;
}

[Serializable]
class GameSave
{
    public int Gold { get; set; }
    public bool Alive;
    public byte Level;
    public sbyte Karma;
    public short Small;
    public ushort Port;
    public uint Seed;
    public long Score;
    public ulong Mask;
    public float Speed;
    public double Ratio;
    public decimal Price;
    public char Rank;
    public char[] Code = [];
    public DateTime SavedAt;
    public TimeSpan PlayTime;
    public Difficulty Difficulty;
    public string Title = "";
    public string Subtitle = "";
    public string Motto = "";
    public string? Nothing;
    public Player Player = new();
    public int[] Scores = [];
    public string?[] Party = [];
    public Item?[] Slots = [];
    public object?[] Mixed = [];
    public int[,] Map = new int[0, 0];
    public int[][] Jagged = [];
    public List<int> Unlocked = [];
    public List<Item> Bag = [];
    public Dictionary<string, int> Flags = [];
    public Dictionary<int, Item> Chests = [];
    public Dictionary<string, int> Empty = [];

    static string Show(Item? i) => i == null ? "null" : $"{i.Id}x{i.Count}";

    public void Print()
    {
        Console.WriteLine($"Gold={Gold} Alive={Alive} Level={Level} Karma={Karma} Small={Small} Port={Port} Seed={Seed} Score={Score} Mask={Mask}");
        Console.WriteLine($"Speed={Speed} Ratio={Ratio} Price={Price} Rank={Rank} Code={new string(Code)}");
        Console.WriteLine($"SavedAt={SavedAt:O} {SavedAt.Kind} PlayTime={PlayTime} Difficulty={Difficulty}");
        Console.WriteLine($"Title={Title} Subtitle={Subtitle} Motto={Motto} Nothing={Nothing ?? "null"}");
        Console.WriteLine($"Player={Player.Name} Hp={Player.Hp} Position={Player.Position.X},{Player.Position.Y} Weapon={Show(Player.Weapon)} Shield={Show(Player.Shield)}");
        Console.WriteLine($"SameWeapon={ReferenceEquals(Player.Weapon, Bag[0])} Rival={Player.Rival!.Name} Cycle={ReferenceEquals(Player.Rival.Rival, Player)}");
        Console.WriteLine($"Scores={string.Join(',', Scores)} Party={string.Join(',', Party.Select(p => p ?? "null"))}");
        Console.WriteLine($"Slots={Slots.Length}:{string.Join(',', Slots.Where(s => s != null).Select(Show))} Mixed={string.Join(',', Mixed.Select(m => m == null ? "null" : $"{m.GetType().Name}:{m}"))}");
        Console.WriteLine($"Map={string.Join(',', Map.Cast<int>())} Jagged={string.Join('|', Jagged.Select(j => string.Join(',', j)))}");
        Console.WriteLine($"Unlocked={string.Join(',', Unlocked)} Bag={string.Join(',', Bag.Select(Show))}");
        Console.WriteLine($"Flags={string.Join(',', Flags)} Chests={string.Join(',', Chests.Select(c => $"{c.Key}:{Show(c.Value)}"))} Empty={Empty.Count}");
    }
}

static class Sample
{
    public static GameSave Create()
    {
        var sword = new Item { Id = "sword", Count = 1 };
        var player = new Player { Name = "Ana", Hp = 87, Position = new Position { X = 1.5f, Y = -2 }, Weapon = sword };
        player.Rival = new Player { Name = "Rui", Rival = player };
        var slots = new Item?[300];
        slots[299] = new Item { Id = "key", Count = 2 };
        return new GameSave
        {
            Gold = 1500, Alive = true, Level = 12, Karma = -5, Small = -300, Port = 65000, Seed = 4000000000,
            Score = 9007199254740993, Mask = ulong.MaxValue, Speed = 0.1f, Ratio = 2.5, Price = 19.90m, Rank = 'Ç',
            Code = ['a', 'é', '\uD83D', '\uDE00'],
            SavedAt = new DateTime(2024, 12, 31, 23, 59, 58, DateTimeKind.Utc).AddTicks(1234567),
            PlayTime = new TimeSpan(1, 2, 3, 4), Difficulty = Difficulty.Hard,
            Title = "aventura", Subtitle = "aventura", Motto = "aventura",
            Player = player, Scores = [10, 20, 30], Party = ["Ana", null, null, "Rui"], Slots = slots,
            Mixed = [7, "texto", null, 1.5, Difficulty.Easy, sword],
            Map = new[,] { { 1, 2, 3 }, { 4, 5, 6 } }, Jagged = [[1], [2, 3]],
            Unlocked = [3, 5, 8], Bag = [sword, new Item { Id = "potion", Count = 9 }],
            Flags = new() { ["intro"] = 1, ["boss"] = 0 }, Chests = new() { [40] = new Item { Id = "gem", Count = 3 } },
        };
    }
}
