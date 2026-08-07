package org.yatharth.musitify.data.entity;

import jakarta.persistence.*;
import lombok.AllArgsConstructor;
import lombok.NoArgsConstructor;

@Entity
@Table(name = "Songs")
@NoArgsConstructor
@AllArgsConstructor
public class Song {
    @Id()
    @GeneratedValue(strategy = GenerationType.IDENTITY)
    private Long id;
    private String title;
//    private String url; Add this once u start storing the url in the frontend
    private Long added_on;
}
