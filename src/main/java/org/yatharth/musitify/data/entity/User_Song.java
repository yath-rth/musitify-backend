package org.yatharth.musitify.data.entity;

import jakarta.persistence.*;
import lombok.AllArgsConstructor;
import lombok.NoArgsConstructor;

@Entity
@Table(name = "User_Song")
@NoArgsConstructor
@AllArgsConstructor
public class User_Song {
    @Id
    @GeneratedValue(strategy = GenerationType.IDENTITY)
    private long id;
    private long song_id;
    private long user_id;
    private long added_on;
}
