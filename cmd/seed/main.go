// seed creates synthetic data only, in a separately configured benchmark database.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"FinanceX/internal/store"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

func main() {
	n := flag.Int("rows", 1200000, "number of synthetic transactions")
	flag.Parse()
	if *n < 1 || *n > 10000000 {
		log.Fatal("rows must be 1..10000000")
	}
	if os.Getenv("ALLOW_SYNTHETIC_SEED") != "true" {
		log.Fatal("set ALLOW_SYNTHETIC_SEED=true and use a dedicated benchmark database")
	}
	password := os.Getenv("BENCH_PASSWORD")
	if len(password) < 12 || len(password) > 72 {
		log.Fatal("BENCH_PASSWORD must be 12–72 bytes")
	}
	db, err := store.Open(os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	if err = store.Migrate(db); err != nil {
		log.Fatal(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		log.Fatal(err)
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		var id int64
		if err := tx.Raw("INSERT INTO users(username,password,full_name,phone_number) VALUES('bench@example.test',?,'Synthetic benchmark','+910000000000') RETURNING id", string(hash)).Scan(&id).Error; err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO transactions(user_id,category_id,type,amount,date,description)
 SELECT ?,c.id,c.type,((i%100000)+1)::numeric/100,DATE '2024-01-01'+((i-1)%731)::int,'Synthetic benchmark'
 FROM generate_series(1,?) i JOIN categories c ON c.user_id IS NULL AND c.name=CASE WHEN i%4=0 THEN 'Salary' ELSE 'Food' END`, id, *n).Error
	})
	if err != nil {
		log.Fatal(err)
	}
	if err = db.Exec("VACUUM (ANALYZE) transactions").Error; err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Created %d synthetic transactions for bench@example.test (2024–2025); no production traffic implied.\n", *n)
}
