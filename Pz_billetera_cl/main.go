package main

import (
	"database/sql"
	"log"
	"net/http"
	"os"
	"strings"

	"Pz_billetera_cl/src/controllers"
	"Pz_billetera_cl/src/integrations/rapyd"
	"Pz_billetera_cl/src/integrations/wompi"
	"Pz_billetera_cl/src/repositories"
	"Pz_billetera_cl/src/routes"
	"Pz_billetera_cl/src/services"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	_ "github.com/lib/pq"
)

func main() {
	dbConn := os.Getenv("DATABASE_URL")
	if dbConn == "" {
		dbConn = "postgres://pujaz_user:pujaz_password@localhost:5432/pujaz_billetera?sslmode=disable"
	}
	
	db, err := sql.Open("postgres", dbConn)
	if err != nil {
		log.Fatalf("Failed to connect to database: %v", err)
	}

	driver, err := postgres.WithInstance(db, &postgres.Config{})
	if err != nil {
		log.Fatalf("Could not create postgres driver: %v", err)
	}
	m, err := migrate.NewWithDatabaseInstance("file://migrations", "postgres", driver)
	if err != nil {
		log.Fatalf("Could not create migrate instance: %v", err)
	}
	if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		log.Printf("Migration Up failed or already applied: %v", err)
	} else {
		log.Println("Database migrations applied successfully")
	}

	// Las bases creadas por los scripts de inicio de Docker no tienen schema_migrations, así que
	// golang-migrate no aplica ahí las migraciones nuevas. La de recargas es idempotente
	// (IF NOT EXISTS): se aplica siempre para que una base existente también la tenga.
	for _, f := range []string{"migrations/000003_topups.up.sql", "migrations/000004_topups_pasarela.up.sql"} {
		if sqlTopups, err := os.ReadFile(f); err != nil {
			log.Printf("No se pudo leer la migración %s: %v", f, err)
		} else if _, err := db.Exec(string(sqlTopups)); err != nil {
			log.Printf("No se pudo aplicar la migración %s: %v", f, err)
		}
	}

	walletRepo := repositories.NewWalletRepository(db)
	walletSvc := services.NewWalletService(walletRepo)
	walletCtrl := controllers.NewWalletController(walletSvc)
	// Recargas con la pasarela de pagos (escenario de interoperabilidad). Sin llaves, las recargas
	// responden 503 y el resto de la billetera funciona igual.
	pasarela := elegirPasarela(os.Getenv("PASARELA"))
	if !pasarela.Habilitada() {
		log.Printf("Pasarela %s sin llaves: las recargas responden 503", pasarela.Nombre())
	} else {
		log.Printf("Pasarela de pagos: %s", pasarela.Nombre())
	}
	urlRegreso := os.Getenv("PAGOS_URL_REGRESO")
	if urlRegreso == "" {
		urlRegreso = "https://localhost:8080/billetera/recarga"
	}
	walletCtrl.Topups = controllers.NewTopupController(services.NewTopupService(walletRepo, pasarela, urlRegreso))

	userRepo := repositories.NewUserRepository(db)
	userSvc := services.NewUserService(userRepo)
	userCtrl := controllers.NewUserController(userSvc)

	mux := http.NewServeMux()
	routes.SetupUserRoutes(mux, userCtrl, walletCtrl)
	routes.SetupHealthRoutes(mux)
	services.InitRabbitMQ(walletSvc)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8082"
	}

	log.Printf("Starting MS Billetera on port %s", port)
	if err := http.ListenAndServe(":"+port, mux); err != nil {
		log.Fatalf("Server failed: %v", err)
	}
}

// elegirPasarela conecta el adaptador de la pasarela al puerto services.PasarelaPagos.
// PASARELA=rapyd (por defecto) o wompi.
func elegirPasarela(nombre string) services.PasarelaPagos {
	if strings.EqualFold(strings.TrimSpace(nombre), "wompi") {
		return wompi.NewClient(wompi.ConfigFromEnv(), nil)
	}
	return rapyd.NewClient(rapyd.ConfigFromEnv(), nil)
}
