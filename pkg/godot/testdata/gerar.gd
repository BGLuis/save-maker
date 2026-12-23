# Gera as amostras desta pasta e confere arquivos editados pelo Save Maker.
#   godot --headless --path <pasta com um project.godot vazio> -s gerar.gd -- gerar <saída>
#   godot --headless --path <pasta com um project.godot vazio> -s gerar.gd -- ler <arquivo>...
# Geradas com o Godot 4.8-stable oficial (Linux x86_64).
extends SceneTree


func dados() -> Dictionary:
	var res := Resource.new()
	res.resource_name = "Espada"
	var inteiros: Array[int] = [1, 2, 3]
	var precos: Dictionary[String, float] = {"pocao": 1.5, "elixir": 20.0}
	return {
		"nome": "Ana \"Aninha\" \\ ção\nsegunda linha",
		"classe": &"guerreira",
		"ouro": 1500,
		"negativo": -7,
		"id_grande": 9007199254740993,
		"vida": 1.0,
		"precisao": 0.1,
		"enorme": 1e300,
		"infinito": -INF,
		"nao_numero": NAN,
		"vivo": true,
		"alvo": null,
		"posicao": Vector2(10, -2.5),
		"celula": Vector2i(3, 4),
		"area": Rect2(1, 2, 3, 4),
		"area_i": Rect2i(1, 2, 3, 4),
		"pos3": Vector3(1, 2, 3),
		"pos3i": Vector3i(1, 2, 3),
		"pos4": Vector4(1, 2, 3, 4),
		"pos4i": Vector4i(1, 2, 3, 4),
		"plano": Plane(0, 1, 0, 5),
		"giro": Quaternion(0, 0, 0, 1),
		"caixa": AABB(Vector3(1, 2, 3), Vector3(4, 5, 6)),
		"t2d": Transform2D(Vector2(1, 2), Vector2(3, 4), Vector2(5, 6)),
		"base": Basis(Vector3(1, 2, 3), Vector3(4, 5, 6), Vector3(7, 8, 9)),
		"t3d": Transform3D(Basis(Vector3(1, 2, 3), Vector3(4, 5, 6), Vector3(7, 8, 9)), Vector3(10, 11, 12)),
		"proj": Projection(Vector4(1, 2, 3, 4), Vector4(5, 6, 7, 8), Vector4(9, 10, 11, 12), Vector4(13, 14, 15, 16)),
		"cor": Color(1, 0.5, 0.25, 1),
		"caminho": NodePath("/root/Mapa/Jogador:position:x"),
		"rid": RID(),
		"chamada": Callable(),
		"sinal": Signal(),
		"bolsa": [1, 1.0, "corda", {"id": 7, "qtd": 2}, []],
		"inteiros": inteiros,
		"precos": precos,
		"mapa": {1: "um", "1": "texto um", Vector2i(1, 2): "porta", 2.5: false},
		"vazio": {},
		"bytes": PackedByteArray([1, 2, 255]),
		"i32": PackedInt32Array([1, -2]),
		"i64": PackedInt64Array([1, 9007199254740993]),
		"f32": PackedFloat32Array([1, 0.5]),
		"f64": PackedFloat64Array([1, 0.1]),
		"textos": PackedStringArray(["a", "", "quatro"]),
		"v2": PackedVector2Array([Vector2(1, 2), Vector2(3, 4)]),
		"v3": PackedVector3Array([Vector3(1, 2, 3)]),
		"cores": PackedColorArray([Color(1, 0, 0, 1)]),
		"v4": PackedVector4Array([Vector4(1, 2, 3, 4)]),
		"objeto": res,
	}


func gerar(dir: String) -> void:
	var d := dados()

	var cfg := ConfigFile.new()
	cfg.set_value("", "versao", 3)
	for k in d:
		cfg.set_value("jogador", k, d[k])
	cfg.set_value("opções [vídeo]", "tela cheia", true)
	cfg.set_value("opções [vídeo]", "volume", 0.8)
	cfg.save(dir + "/config.cfg")
	cfg.save_encrypted_pass(dir + "/cifrado.cfg", "senha")

	var f := FileAccess.open(dir + "/objetos.sav", FileAccess.WRITE)
	f.store_var(d, true)
	f.close()

	d.erase("objeto")
	f = FileAccess.open(dir + "/dicionario.save", FileAccess.WRITE)
	f.store_var(d)
	f.close()

	f = FileAccess.open(dir + "/sequencia.dat", FileAccess.WRITE)
	for v in [1500, "Ana", 1.0, 0.1, 9007199254740993, true, null, Vector2(1, 2), [1, 2]]:
		f.store_var(v)
	f.close()


# Uma linha por valor, com o tipo, para comparar antes e depois da edição.
func mostrar(nome: String, v: Variant) -> void:
	if v is Object:
		print(nome, " = ", type_string(typeof(v)), " ", v.get_class(), " ", v.get("resource_name"))
	elif v is Dictionary:
		for k in v:
			mostrar(nome + "/" + type_string(typeof(k)) + " " + str(k), v[k])
	else:
		print(nome, " = ", type_string(typeof(v)), " ", var_to_str(v))


func ler(path: String) -> void:
	print("== ", path.get_file())
	if path.get_extension() == "cfg":
		var cfg := ConfigFile.new()
		var err := cfg.load(path)
		if err != OK:
			print("ERRO ", error_string(err))
			return
		for s in cfg.get_sections():
			for k in cfg.get_section_keys(s):
				mostrar("[" + s + "] " + k, cfg.get_value(s, k))
		return
	var f := FileAccess.open(path, FileAccess.READ)
	var i := 0
	while f.get_position() < f.get_length():
		mostrar(str(i), f.get_var(true))
		i += 1


func _init() -> void:
	var args := OS.get_cmdline_user_args()
	if args[0] == "gerar":
		gerar(args[1])
	else:
		for p in args.slice(1):
			ler(p)
	quit()
