package org.yatharth.musitify.data.entity;

import jakarta.persistence.*;
import lombok.AllArgsConstructor;
import lombok.Data;
import lombok.NoArgsConstructor;

@Entity
@Table(name = "User_Song")
@NoArgsConstructor
@AllArgsConstructor
@Data
public class User_Song {
    @Id
    private String id;
    private long song_id;
    private long user_id;
    private long added_on;
}
